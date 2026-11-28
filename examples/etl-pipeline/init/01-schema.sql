-- Runs once, on the first start of the warehouse (empty data volume).

-- Orders aggregated per window and product.
CREATE TABLE order_stats (
    window_start timestamptz   NOT NULL,
    product      text          NOT NULL,
    orders       integer       NOT NULL,
    items        integer       NOT NULL,
    revenue      numeric(12,2) NOT NULL,
    updated_at   timestamptz   NOT NULL DEFAULT now(),
    PRIMARY KEY (window_start, product)
);

-- Sensor readings aggregated per window and sensor.
CREATE TABLE sensor_stats (
    window_start timestamptz NOT NULL,
    sensor_id    text        NOT NULL,
    readings     integer     NOT NULL,
    temp_sum     double precision NOT NULL,   -- kept so later batches can be merged exactly
    temp_min     double precision NOT NULL,
    temp_max     double precision NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (window_start, sensor_id)
);

CREATE VIEW sensor_averages AS
SELECT window_start, sensor_id, readings,
       round((temp_sum / readings)::numeric, 2) AS temp_avg,
       round(temp_min::numeric, 2)              AS temp_min,
       round(temp_max::numeric, 2)              AS temp_max
FROM sensor_stats;

-- End-to-end latency: how far behind "now" the newest stored window is.
CREATE VIEW freshness AS
SELECT 'orders'  AS stream, max(window_start) AS newest_window, now() - max(updated_at) AS since_last_write FROM order_stats
UNION ALL
SELECT 'sensors' AS stream, max(window_start), now() - max(updated_at) FROM sensor_stats;
