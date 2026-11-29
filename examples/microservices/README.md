# Microservices

Two services that call each other by name, behind a gateway, with steady traffic. Every order
goes through `orders`, which first asks `users` whether the user exists, so a problem in `users`
shows up in `orders`. Everything is standard-library Python: images build in seconds, and the
metrics endpoint is hand-written, so you can see exactly what Prometheus reads.

```
traffic ─> gateway (nginx :8081) ─┬─> users
                                  └─> orders ─> users
```

| Node | What it does |
|---|---|
| `gateway` | Catalog nginx; routes `/api/users` and `/api/orders` by path ([gateway/default.conf](gateway/default.conf)) |
| `users` | Owns five users; `GET /users`, `GET /users/<id>` |
| `orders` | `POST /orders` checks the user with `users` (1s timeout), then stores the order; `GET /orders` |
| `traffic` | About 5 requests/s through the gateway; 1 order in 6 is for a user that doesn't exist (422, on purpose) |

`users`, `orders` and `traffic` are one image built from [services/](services/), started with different commands.

## Run it

```sh
envforge up -f examples/microservices/envforge.yaml
curl http://localhost:8081/api/users
curl -X POST http://localhost:8081/api/orders -d '{"user_id": 3, "item": "lamp"}'
curl http://localhost:8081/api/orders
```

With the platform running, the services' `/metrics` are scraped:

| PromQL | What it shows |
|---|---|
| `sum by (code) (rate(orders_requests_total{env="shop", route="/orders"}[1m]))` | orders per second by status: 201 created, 422 unknown user, 503 users unavailable |
| `histogram_quantile(0.95, sum by (le) (rate(orders_request_duration_seconds_bucket{env="shop"}[1m])))` | p95 time to place an order |
| `sum by (outcome) (rate(orders_downstream_calls_total{env="shop"}[1m]))` | calls from orders to users: ok, 404, unreachable |

## Experiment: a slow dependency

[experiments/users-latency.yaml](experiments/users-latency.yaml) adds 300ms to every response of
`users` for a minute. The hypothesis: orders get slower, but stay under their 1s timeout, so none fails.

```sh
envforge experiment run -f examples/microservices/envforge.yaml examples/microservices/experiments/users-latency.yaml
```

It passes. But **the first version of this experiment failed**, and the reason is worth knowing.
The traffic generator used to be a *closed loop*: send a request, wait for the answer, send the
next. When `users` got slower, every order took longer, so the generator itself sent fewer: the
order rate fell below the hypothesis. Real users don't wait for each other. Arrivals keep coming
whatever the response time, which is an *open* workload. A closed-loop load generator slows down
with the system it measures, and so under-reports how much a slowdown hurts (look up "coordinated
omission"). The generator now starts requests on a schedule, each in its own thread
([services/traffic.py](services/traffic.py)), and the order rate holds during the fault.

Also note how the latency is measured: the p95 during the fault reads about 0.49s for a 300ms
delay. `histogram_quantile` interpolates inside a bucket (here 0.25–0.5s), so with coarse buckets
it reports a value near the bucket's upper end. Finer buckets around the values you care about
give truer numbers.

## More to try

- `envforge chaos latency --env shop users 1500ms`: past orders' 1s timeout, so orders fail with 503 after
  1.0s, and `orders_downstream_calls_total{outcome="unreachable"}` climbs.
- `envforge chaos kill --env shop users -d 30s`: orders fail with 503 too, but after **2.5s**, not 1s. A
  stopped container's name disappears from Docker's DNS. Looking up the now-unknown name `users` goes to
  the upstream resolver, which takes a while to say "no", and the 1s timeout covers connecting and
  reading, not the name lookup. Timeouts rarely cover as much as you'd think.
- `envforge chaos stress --env shop orders --cpu 2`: the 0.5-core limit is shared with busy workers; watch the p95.
- `RATE=50 envforge up ...`: more traffic. Where does it start to hurt?
