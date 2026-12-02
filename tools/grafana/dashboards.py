#!/usr/bin/env python3
"""Generates the Grafana dashboards of the envforge platform.

The JSON files in platform/grafana/dashboards/ are generated: edit this file,
then run (Python 3.9+, no dependencies):

    python tools/grafana/dashboards.py

and commit both. `go test ./internal/platform` checks the generated files.
Every dashboard has a fixed uid (envforge links to it), the tag "envforge"
(they link to each other) and an `env` variable kept across links.
"""
import json
import os
import sys

PROM = {"type": "prometheus", "uid": "prometheus"}
LOKI = {"type": "loki", "uid": "loki"}
OUT = os.path.join(os.path.dirname(__file__), "..", "..", "platform", "grafana", "dashboards")

GREEN_ORANGE_RED = {"mode": "absolute", "steps": [
    {"color": "green", "value": None}, {"color": "orange", "value": 0.8}, {"color": "red", "value": 0.95}]}


class Dashboard:
    """Collects panels, laid out left to right in rows of 24 columns."""

    def __init__(self, uid, title, description, variables):
        self.uid, self.title, self.description = uid, title, description
        self.variables = variables
        self.annotations = []
        self.panels = []
        self.x = self.y = self.row_h = 0

    # -- layout --------------------------------------------------------------

    def _place(self, w, h):
        if self.x + w > 24:
            self.newline()
        pos = {"x": self.x, "y": self.y, "w": w, "h": h}
        self.x += w
        self.row_h = max(self.row_h, h)
        return pos

    def newline(self):
        self.y += self.row_h
        self.x = self.row_h = 0

    def row(self, title):
        self.newline()
        self.panels.append({"id": len(self.panels) + 1, "type": "row", "title": title, "collapsed": False,
                            "gridPos": {"x": 0, "y": self.y, "w": 24, "h": 1}, "panels": []})
        self.y += 1

    # -- panels --------------------------------------------------------------

    def panel(self, kind, title, queries, w, h, unit=None, desc=None, ds=PROM, legend="{{node}}", table=False):
        """queries: a PromQL/LogQL string, or a list of strings or (expr, legend) pairs."""
        if isinstance(queries, str):
            queries = [queries]
        targets = []
        for i, q in enumerate(queries):
            expr, leg = q if isinstance(q, tuple) else (q, legend)
            t = {"refId": chr(65 + i), "datasource": ds, "expr": expr, "legendFormat": leg}
            if table:
                t.update(format="table", instant=True)
            targets.append(t)
        p = {"id": len(self.panels) + 1, "type": kind, "title": title, "datasource": ds,
             "gridPos": self._place(w, h), "targets": targets,
             "fieldConfig": {"defaults": {}, "overrides": []}, "options": {}}
        if unit:
            p["fieldConfig"]["defaults"]["unit"] = unit
        if desc:
            p["description"] = desc
        if kind == "timeseries":
            p["fieldConfig"]["defaults"]["custom"] = {"fillOpacity": 10, "showPoints": "never"}
            p["options"] = {"legend": {"displayMode": "table", "placement": "right", "calcs": ["lastNotNull", "max"]},
                            "tooltip": {"mode": "multi", "sort": "desc"}}
        elif kind == "stat":
            p["options"] = {"reduceOptions": {"calcs": ["lastNotNull"]}, "colorMode": "value",
                            "graphMode": "area", "textMode": "value"}
        self.panels.append(p)
        return p

    def stat(self, title, expr, unit=None, desc=None, w=4, h=4, thresholds=None, maximum=None):
        p = self.panel("stat", title, expr, w, h, unit=unit, desc=desc, legend="")
        if thresholds:
            p["fieldConfig"]["defaults"]["thresholds"] = thresholds
        if maximum is not None:
            p["fieldConfig"]["defaults"]["max"] = maximum
        return p

    def ts(self, title, queries, unit=None, desc=None, w=12, h=8, legend="{{node}}", ds=PROM, compact=False):
        p = self.panel("timeseries", title, queries, w, h, unit=unit, desc=desc, legend=legend, ds=ds)
        if compact:
            p["options"]["legend"] = {"displayMode": "list", "placement": "bottom"}
        return p

    def table(self, title, queries, columns, w=24, h=7, desc=None, units=None, ds=PROM, mappings=None):
        """columns: {source field: display name}, in display order. Fields "Value #A"... are query results."""
        p = self.panel("table", title, queries, w, h, desc=desc, ds=ds, legend="", table=True)
        names = list(columns.values())
        p["transformations"] = [
            {"id": "merge", "options": {}},
            {"id": "organize", "options": {"indexByName": {k: i for i, k in enumerate(columns)}, "renameByName": columns}},
            {"id": "filterFieldsByName", "options": {"include": {"names": names}}}]
        overrides = []
        for name, unit in (units or {}).items():
            prop = {"id": "decimals", "value": unit} if isinstance(unit, int) else {"id": "unit", "value": unit}
            overrides.append({"matcher": {"id": "byName", "options": name}, "properties": [prop]})
        for name, colors in (mappings or {}).items():
            overrides.append({"matcher": {"id": "byName", "options": name}, "properties": [
                {"id": "mappings", "value": [{"type": "value", "options": colors}]},
                {"id": "custom.cellOptions", "value": {"type": "color-text"}}]})
        p["fieldConfig"]["overrides"] = overrides
        p["options"] = {"showHeader": True, "sortBy": [{"displayName": names[0]}]}
        return p

    def logs(self, title, expr, w=24, h=12, desc=None):
        p = self.panel("logs", title, expr, w, h, desc=desc, ds=LOKI, legend="")
        p["options"] = {"showTime": True, "wrapLogMessage": True, "sortOrder": "Descending",
                        "enableLogDetails": True, "dedupStrategy": "none", "prettifyLogMessage": False}
        return p

    # -- output --------------------------------------------------------------

    def json(self):
        return {
            "uid": self.uid, "title": self.title, "description": self.description, "tags": ["envforge"],
            "editable": True, "graphTooltip": 1, "refresh": "10s", "schemaVersion": 41, "version": 1,
            "time": {"from": "now-15m", "to": "now"},
            "templating": {"list": self.variables},
            "annotations": {"list": self.annotations},
            # Every envforge dashboard, in a dropdown, keeping the selected environment.
            "links": [{"type": "dashboards", "tags": ["envforge"], "asDropdown": True, "title": "envforge",
                       "includeVars": True, "keepTime": True}],
            "panels": self.panels,
        }


# Chaos faults (ADR-0034) as annotations: their helpers log "envforge-chaos injected/reverted ..."
CHAOS_ANNOTATION = {
    "name": "Chaos", "enable": True, "iconColor": "red", "datasource": LOKI,
    "expr": '{env="$env", chaos=~".+"} |= "envforge-chaos"',
    "target": {"expr": '{env="$env", chaos=~".+"} |= "envforge-chaos"', "refId": "Chaos"},
    "tagKeys": "chaos,node", "textFormat": "{{__line__}}", "titleFormat": "chaos",
}


def env_var(metric):
    """The Environment variable, listing environments that report `metric`."""
    q = f'label_values({metric}{{env!=""}}, env)'
    return {"name": "env", "label": "Environment", "type": "query", "datasource": PROM,
            "query": {"query": q, "refId": "env"}, "definition": q, "refresh": 2, "sort": 1}


def node_var(metric, label="Node", multi=True):
    q = f'label_values({metric}{{env="$env"}}, node)'
    v = {"name": "node", "label": label, "type": "query", "datasource": PROM,
         "query": {"query": q, "refId": "node"}, "definition": q, "refresh": 2, "sort": 1}
    if multi:
        v.update(multi=True, includeAll=True, allValue=".+", current={"text": "All", "value": "$__all"})
    return v


def textbox(name, label):
    return {"name": name, "label": label, "type": "textbox", "query": "", "current": {"text": "", "value": ""}}


# ---------------------------------------------------------------------------
# Environment overview (container metrics from cAdvisor, logs, alerts)
# ---------------------------------------------------------------------------

def environment():
    d = Dashboard("envforge-env", "Environment overview",
                  "Container metrics of one envforge environment, from cAdvisor.",
                  [env_var("container_last_seen"), node_var("container_last_seen"), textbox("search", "Search logs")])
    d.annotations.append(CHAOS_ANNOTATION)
    S = 'env="$env", node=~"$node"'
    d.row("Environment $env")
    d.stat("Nodes reporting", f"count(container_last_seen{{{S}}})",
           desc="Containers of the environment seen by cAdvisor in the last scrape.")
    d.stat("CPU (cores)", f"sum(rate(container_cpu_usage_seconds_total{{{S}}}[$__rate_interval]))", unit="short")
    d.stat("Memory (working set)", f"sum(container_memory_working_set_bytes{{{S}}})", unit="bytes")
    d.stat("Network in", f"sum(rate(container_network_receive_bytes_total{{{S}}}[$__rate_interval]))", unit="Bps")
    d.stat("Network out", f"sum(rate(container_network_transmit_bytes_total{{{S}}}[$__rate_interval]))", unit="Bps")
    d.stat("Closest to memory limit",
           f"max(container_memory_working_set_bytes{{{S}}} / (container_spec_memory_limit_bytes{{{S}}} > 0))",
           unit="percentunit", maximum=1, thresholds=GREEN_ORANGE_RED,
           desc="The highest memory use relative to its limit across the nodes. At 100% the kernel kills the process (OOM).")

    # Every query is aggregated by node, so `node` is the only label: the merge
    # transformation joins rows on all labels, and raw cAdvisor series differ in
    # theirs (metric name, id, image...), which split each node over two rows.
    d.table("Nodes", [
        f"max by (node) (time() - container_start_time_seconds{{{S}}})",
        f"sum by (node) (rate(container_cpu_usage_seconds_total{{{S}}}[$__rate_interval]))",
        f"sum by (node) (container_memory_working_set_bytes{{{S}}})",
        f"max by (node) (container_spec_memory_limit_bytes{{{S}}} > 0)"],
        {"node": "node", "Value #A": "Age", "Value #B": "CPU (cores)", "Value #C": "Memory", "Value #D": "Memory limit"},
        units={"Age": "s", "CPU (cores)": 3, "Memory": "bytes", "Memory limit": "bytes"},
        desc="Age counts from when the container was created; a restart does not reset it.")

    al = d.table("Alerts", 'ALERTS{env="$env"}',
                 {"severity": "Severity", "alertname": "Alert", "node": "Node", "alertstate": "State"}, h=6,
                 desc="Pending and firing alerts of the environment (rules: platform/prometheus/rules). Also: envforge alerts --env $env",
                 mappings={"Severity": {"critical": {"color": "red"}, "warning": {"color": "orange"}, "info": {"color": "blue"}},
                           "State": {"firing": {"color": "red"}, "pending": {"color": "yellow"}}})
    al["transformations"] = al["transformations"][1:]  # one query: nothing to merge
    al["fieldConfig"]["defaults"]["noValue"] = "No alerts"

    d.row("Resources per node")
    d.ts("CPU (cores)", f"sum by (node) (rate(container_cpu_usage_seconds_total{{{S}}}[$__rate_interval]))", unit="short",
         desc="1 = one full CPU core. Compare with the node's resources.cpus limit.")
    d.ts("Memory (working set)", f"container_memory_working_set_bytes{{{S}}}", unit="bytes",
         desc="The memory the kernel counts against the limit. Hitting resources.memory means an OOM kill.")
    d.ts("Network received", f"sum by (node) (rate(container_network_receive_bytes_total{{{S}}}[$__rate_interval]))", unit="Bps")
    d.ts("Network sent", f"sum by (node) (rate(container_network_transmit_bytes_total{{{S}}}[$__rate_interval]))", unit="Bps")
    d.ts("CPU throttled",
         f"sum by (node) (rate(container_cpu_cfs_throttled_periods_total{{{S}}}[$__rate_interval])) / sum by (node) (rate(container_cpu_cfs_periods_total{{{S}}}[$__rate_interval]))",
         unit="percentunit",
         desc="Share of scheduling periods in which the node wanted more CPU than resources.cpus allows. Sustained values above a few percent mean the limit slows the node down.")
    d.ts("Memory used vs limit", f"container_memory_working_set_bytes{{{S}}} / (container_spec_memory_limit_bytes{{{S}}} > 0)",
         unit="percentunit", desc="At 100% the kernel kills the node's process (OOM). Raise resources.memory or reduce the load.")

    d.row("Docker host")
    d.ts("Host CPU used", [('1 - avg by (host) (rate(node_cpu_seconds_total{mode="idle"}[$__rate_interval]))', "{{host}}")],
         unit="percentunit", w=6, h=7, desc="On Docker Desktop this is the Linux VM that runs the containers.")
    d.ts("Host memory used", [("1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes", "{{host}}")],
         unit="percentunit", w=6, h=7)
    d.ts("Host disk I/O", [("sum by (host) (rate(node_disk_read_bytes_total[$__rate_interval]))", "read {{host}}"),
                           ("sum by (host) (rate(node_disk_written_bytes_total[$__rate_interval]))", "written {{host}}")],
         unit="Bps", w=6, h=7,
         desc="Per-node disk I/O needs blkio cgroup statistics, which Docker Desktop's VM does not provide; on Linux hosts cAdvisor reports them.")
    d.ts("CPU by environment", [('sum by (env) (rate(container_cpu_usage_seconds_total{env!=""}[$__rate_interval]))', "{{env}}")],
         unit="short", w=6, h=7, desc="All environments, including the platform itself.")
    d.ts("Host temperature", [("max by (host) (node_thermal_zone_temp)", "{{host}}")], unit="celsius", h=7,
         desc="From remote hosts' agents (envforge host bootstrap). Raspberry Pis throttle the CPU from about 80 °C. Docker Desktop's VM has no sensors.")
    d.ts("Host CPU frequency", [("avg by (host) (node_cpu_scaling_frequency_hertz)", "{{host}}")], unit="hertz", h=7,
         desc="A frequency that drops under load means the host throttles (heat or power supply on a Pi).")

    d.row("Service metrics")
    svc = d.table("Scrape targets", [
        'up{job="services", env="$env", node=~"$node"}',
        'scrape_duration_seconds{job="services", env="$env", node=~"$node"}',
        'scrape_samples_scraped{job="services", env="$env", node=~"$node"}'],
        {"node": "node", "Value #A": "Up", "Value #B": "Scrape time", "Value #C": "Series"}, h=6,
        units={"Scrape time": "s"}, mappings={"Up": {"0": {"text": "down", "color": "red"}, "1": {"text": "up", "color": "green"}}},
        desc='Nodes with a metrics: endpoint (your own /metrics and catalog exporters), scraped every 10s by the platform\'s Alloy. Query their series in Explore, e.g. {env="$env", job="services"}.')
    svc["fieldConfig"]["defaults"]["noValue"] = "No metrics endpoints"

    L = 'env="$env", node=~"$node"'
    F = '|~ "(?i)$search"'
    d.row("Logs")
    d.ts("Log lines", f"sum by (node) (count_over_time({{{L}}} {F} [$__auto]))", unit="short", ds=LOKI, h=7, compact=True,
         desc="Log lines per node, from Loki. A sudden burst often marks a problem.")
    d.ts("Error lines", f'sum by (node) (count_over_time({{{L}}} {F} | detected_level=~"error|fatal|critical" [$__auto]))',
         unit="short", ds=LOKI, h=7, compact=True,
         desc="Lines Loki classified as error, fatal or critical (detected from the log format and keywords).")
    d.logs("Logs", f"{{{L}}} {F}", h=14,
           desc="All nodes of the environment, newest first. Type in the Search box to filter (case-insensitive regex).")
    return d


# ---------------------------------------------------------------------------
# Catalog services (exporters added by the catalog, ADR-0031)
# ---------------------------------------------------------------------------

def postgres():
    d = Dashboard("envforge-postgres", "PostgreSQL",
                  "Catalog postgres nodes, from their <node>-exporter (postgres_exporter).",
                  [env_var("pg_up"), node_var("pg_up", label="Exporter", multi=False)])
    S = 'env="$env", node="$node"'
    DB = S + ', datname!~"template.*|postgres"'
    d.row("Overview")
    d.stat("Up", f"pg_up{{{S}}}", desc="1 when the exporter can query the database.")
    d.stat("Connections", f"sum(pg_stat_activity_count{{{S}}})", desc="Open connections, all states.")
    d.stat("Connections used", f"sum(pg_stat_activity_count{{{S}}}) / max(pg_settings_max_connections{{{S}}})",
           unit="percentunit", maximum=1, thresholds=GREEN_ORANGE_RED, desc="Against max_connections.")
    d.stat("Commits/s", f"sum(rate(pg_stat_database_xact_commit{{{DB}}}[$__rate_interval]))", unit="short")
    d.stat("Cache hit ratio",
           f"sum(rate(pg_stat_database_blks_hit{{{DB}}}[$__rate_interval])) / (sum(rate(pg_stat_database_blks_hit{{{DB}}}[$__rate_interval])) + sum(rate(pg_stat_database_blks_read{{{DB}}}[$__rate_interval])))",
           unit="percentunit", maximum=1,
           desc="Share of block reads served from shared buffers. Below ~90% the working set doesn't fit in memory.")
    d.stat("Database size", f"sum(pg_database_size_bytes{{{DB}}})", unit="bytes")

    d.row("Activity")
    d.ts("Transactions", [(f"sum by (datname) (rate(pg_stat_database_xact_commit{{{DB}}}[$__rate_interval]))", "commit {{datname}}"),
                          (f"sum by (datname) (rate(pg_stat_database_xact_rollback{{{DB}}}[$__rate_interval]))", "rollback {{datname}}")],
         unit="short", desc="Per second.")
    d.ts("Rows", [(f"sum(rate(pg_stat_database_tup_inserted{{{DB}}}[$__rate_interval]))", "inserted"),
                  (f"sum(rate(pg_stat_database_tup_updated{{{DB}}}[$__rate_interval]))", "updated"),
                  (f"sum(rate(pg_stat_database_tup_deleted{{{DB}}}[$__rate_interval]))", "deleted"),
                  (f"sum(rate(pg_stat_database_tup_fetched{{{DB}}}[$__rate_interval]))", "fetched")],
         unit="short", desc="Rows per second. An upsert that hits an existing row counts as updated.")
    d.ts("Connections by state", [(f"sum by (state) (pg_stat_activity_count{{{S}}})", "{{state}}")], unit="short",
         desc='"idle in transaction" for long means a client holds a transaction open.')
    d.ts("Locks", [(f"sum by (mode) (pg_locks_count{{{S}}})", "{{mode}}")], unit="short")
    d.ts("Longest transaction", [(f"max by (state) (pg_stat_activity_max_tx_duration{{{S}}})", "{{state}}")], unit="s",
         desc="Long transactions block vacuum and hold locks.")
    d.ts("Temp files and deadlocks", [(f"sum(rate(pg_stat_database_temp_bytes{{{DB}}}[$__rate_interval]))", "temp bytes/s"),
                                      (f"sum(increase(pg_stat_database_deadlocks{{{DB}}}[$__rate_interval]))", "deadlocks")],
         desc="Temp files: sorts and hashes that didn't fit in work_mem.")

    d.row("Tables")
    d.table("Tables", [f"pg_stat_user_tables_n_live_tup{{{S}}}", f"pg_stat_user_tables_n_dead_tup{{{S}}}",
                       f"pg_stat_user_tables_size_bytes{{{S}}}",
                       f"rate(pg_stat_user_tables_n_tup_ins{{{S}}}[5m]) + rate(pg_stat_user_tables_n_tup_upd{{{S}}}[5m])",
                       f"pg_stat_user_tables_autovacuum_count{{{S}}}"],
            {"datname": "Database", "schemaname": "Schema", "relname": "Table", "Value #A": "Live rows", "Value #B": "Dead rows",
             "Value #C": "Size", "Value #D": "Writes/s", "Value #E": "Autovacuums"},
            units={"Size": "bytes", "Writes/s": 2}, h=8,
            desc="Dead rows are left by updates and deletes until vacuum reclaims them.")
    return d


def kafka():
    d = Dashboard("envforge-kafka", "Kafka",
                  "Catalog kafka nodes, from their <node>-exporter (kafka-exporter): topics, offsets and consumer lag.",
                  [env_var("kafka_brokers"), node_var("kafka_brokers", label="Exporter", multi=False)])
    S = 'env="$env", node="$node"'
    T = S + ', topic!~"__.*"'
    d.row("Overview")
    d.stat("Brokers", f"max(kafka_brokers{{{S}}})")
    d.stat("Topics", f"count(kafka_topic_partitions{{{T}}})", desc="Internal topics (__consumer_offsets) excluded.")
    d.stat("Partitions", f"sum(kafka_topic_partitions{{{T}}})")
    d.stat("Messages in/s", f"sum(rate(kafka_topic_partition_current_offset{{{T}}}[$__rate_interval]))", unit="short")
    d.stat("Total consumer lag", f"sum(kafka_consumergroup_lag{{{S}}})", unit="short",
           desc="Messages written but not yet committed by their consumer groups.")
    d.stat("Under-replicated", f"sum(kafka_topic_partition_under_replicated_partition{{{S}}})",
           desc="Always 0 on a single broker.")

    d.row("Consumer groups")
    d.ts("Lag by group and topic", [(f"sum by (consumergroup, topic) (kafka_consumergroup_lag{{{S}}})", "{{consumergroup}} / {{topic}}")],
         unit="short", desc="Steady lag is fine; lag that keeps growing means the consumer can't keep up (alert: KafkaConsumerLagGrowing).")
    d.ts("Consumed/s", [(f"sum by (consumergroup, topic) (rate(kafka_consumergroup_current_offset{{{S}}}[$__rate_interval]))", "{{consumergroup}} / {{topic}}")],
         unit="short", desc="Rate at which each group commits offsets.")
    d.table("Lag per partition", [f"kafka_consumergroup_lag{{{S}}}", f"kafka_consumergroup_current_offset{{{S}}}"],
            {"consumergroup": "Group", "topic": "Topic", "partition": "Partition", "Value #A": "Lag", "Value #B": "Committed offset"},
            w=16, h=8, desc="Uneven lag across partitions points at a skewed key or a slow consumer instance.")
    d.ts("Members", [(f"max by (consumergroup) (kafka_consumergroup_members{{{S}}})", "{{consumergroup}}")], w=8, h=8,
         desc="Consumers in each group. 0 means the group is inactive: its lag grows.")

    d.row("Topics")
    d.ts("Messages in/s per topic", [(f"sum by (topic) (rate(kafka_topic_partition_current_offset{{{T}}}[$__rate_interval]))", "{{topic}}")],
         unit="short")
    d.ts("Retained messages per topic", [(f"sum by (topic) (kafka_topic_partition_current_offset{{{T}}} - kafka_topic_partition_oldest_offset{{{T}}})", "{{topic}}")],
         unit="short", desc="Messages still on disk, between the oldest and the newest offset (retention removes old segments).")
    return d


def redis():
    d = Dashboard("envforge-redis", "Redis",
                  "Catalog redis nodes, from their <node>-exporter (redis_exporter).",
                  [env_var("redis_up"), node_var("redis_up", label="Exporter", multi=False)])
    S = 'env="$env", node="$node"'
    d.row("Overview")
    d.stat("Up", f"redis_up{{{S}}}")
    d.stat("Uptime", f"redis_uptime_in_seconds{{{S}}}", unit="s")
    d.stat("Clients", f"redis_connected_clients{{{S}}}")
    d.stat("Commands/s", f"sum(rate(redis_commands_processed_total{{{S}}}[$__rate_interval]))", unit="short")
    d.stat("Hit ratio",
           f"sum(rate(redis_keyspace_hits_total{{{S}}}[$__rate_interval])) / (sum(rate(redis_keyspace_hits_total{{{S}}}[$__rate_interval])) + sum(rate(redis_keyspace_misses_total{{{S}}}[$__rate_interval])))",
           unit="percentunit", maximum=1, desc="Reads that found their key. A cache with a low hit ratio is mostly overhead.")
    d.stat("Memory vs maxmemory", f"redis_memory_used_bytes{{{S}}} / (redis_memory_max_bytes{{{S}}} > 0)", unit="percentunit",
           maximum=1, thresholds=GREEN_ORANGE_RED, desc="At 100% Redis evicts keys (policy allkeys-lru in the catalog template).")

    d.row("Commands")
    d.ts("Commands/s by command", [(f"sum by (cmd) (rate(redis_commands_total{{{S}}}[$__rate_interval]))", "{{cmd}}")], unit="short")
    d.ts("p99 latency by command",
         [(f"histogram_quantile(0.99, sum by (le, cmd) (rate(redis_commands_latencies_usec_bucket{{{S}}}[$__rate_interval]))) / 1e6", "{{cmd}}")],
         unit="s", desc="Time spent inside Redis, not including the network.")
    d.ts("Hits and misses", [(f"sum(rate(redis_keyspace_hits_total{{{S}}}[$__rate_interval]))", "hits"),
                             (f"sum(rate(redis_keyspace_misses_total{{{S}}}[$__rate_interval]))", "misses")], unit="short")
    d.ts("Network", [(f"rate(redis_net_input_bytes_total{{{S}}}[$__rate_interval])", "in"),
                     (f"rate(redis_net_output_bytes_total{{{S}}}[$__rate_interval])", "out")], unit="Bps")

    d.row("Memory and keys")
    d.ts("Memory", [(f"redis_memory_used_bytes{{{S}}}", "used"), (f"redis_memory_used_rss_bytes{{{S}}}", "rss"),
                    (f"redis_memory_max_bytes{{{S}}} > 0", "maxmemory")], unit="bytes",
         desc="RSS above used means fragmentation; the container memory limit applies to RSS.")
    d.ts("Keys", [(f"sum by (db) (redis_db_keys{{{S}}})", "{{db}}")], unit="short")
    d.ts("Evicted and expired", [(f"rate(redis_evicted_keys_total{{{S}}}[$__rate_interval])", "evicted"),
                                 (f"rate(redis_expired_keys_total{{{S}}}[$__rate_interval])", "expired")], unit="short",
         desc="Evictions mean maxmemory is reached: data is dropped to make room.")
    return d


# ---------------------------------------------------------------------------
# The ETL example (examples/etl-pipeline): application metrics + its services
# ---------------------------------------------------------------------------

def etl():
    d = Dashboard("envforge-etl", "ETL pipeline",
                  "examples/etl-pipeline: sources -> Kafka -> processor -> Postgres, from the application's own metrics and the catalog exporters.",
                  [env_var("etl_events_processed_total")])
    d.annotations.append(CHAOS_ANNOTATION)
    E = 'env="$env"'
    d.row("End to end")
    d.stat("Produced/s", f"sum(rate(etl_events_produced_total{{{E}}}[$__rate_interval]))", unit="short",
           desc="Events the sources got acknowledged by Kafka.")
    d.stat("Processed/s", f"sum(rate(etl_events_processed_total{{{E}}}[$__rate_interval]))", unit="short",
           desc="Events the processor stored in Postgres.")
    d.stat("Waiting in Kafka", f'sum(kafka_consumergroup_lag{{{E}, consumergroup="processor"}})', unit="short",
           desc="Consumer lag of the processor's group.")
    d.stat("Event latency", f"max(etl_event_latency_seconds{{{E}}})", unit="s",
           thresholds={"mode": "absolute", "steps": [{"color": "green", "value": None}, {"color": "orange", "value": 5}, {"color": "red", "value": 30}]},
           desc="Age of the newest event when its batch was stored: source to warehouse.")
    d.stat("Since last flush", f"time() - max(etl_last_flush_timestamp_seconds{{{E}}})", unit="s",
           thresholds={"mode": "absolute", "steps": [{"color": "green", "value": None}, {"color": "orange", "value": 10}, {"color": "red", "value": 30}]},
           desc="The processor flushes every 2s while events arrive.")
    d.stat("Delivery failures", f"sum(increase(etl_delivery_failures_total{{{E}}}[$__range])) or vector(0)",
           desc="Events Kafka did not acknowledge in the selected time range.")

    d.row("Flow")
    d.ts("Events in and out", [(f"sum by (topic) (rate(etl_events_produced_total{{{E}}}[$__rate_interval]))", "produced {{topic}}"),
                               (f"sum by (topic) (rate(etl_events_processed_total{{{E}}}[$__rate_interval]))", "processed {{topic}}")],
         unit="short", desc="When processed stays below produced, the lag grows.")
    d.ts("Consumer lag", [(f'sum by (topic) (kafka_consumergroup_lag{{{E}, consumergroup="processor"}})', "{{topic}}")], unit="short",
         desc="Stop the processor (docker stop etl-processor) and watch it grow, then drain on restart.")
    d.ts("Event latency", [(f"etl_event_latency_seconds{{{E}}}", "{{topic}}")], unit="s")
    d.ts("Flush duration", [(f"histogram_quantile(0.5, sum by (le) (rate(etl_flush_duration_seconds_bucket{{{E}}}[$__rate_interval])))", "p50"),
                            (f"histogram_quantile(0.95, sum by (le) (rate(etl_flush_duration_seconds_bucket{{{E}}}[$__rate_interval])))", "p95"),
                            (f"histogram_quantile(0.99, sum by (le) (rate(etl_flush_duration_seconds_bucket{{{E}}}[$__rate_interval])))", "p99")],
         unit="s", desc="One Postgres transaction plus the Kafka offset commit.")

    d.row("Warehouse")
    W = E + ', datname="analytics"'
    d.ts("Upserts/s by table", [(f"sum by (table) (rate(etl_rows_upserted_total{{{E}}}[$__rate_interval]))", "{{table}}")], unit="short",
         desc="Aggregate rows written by the processor (one per window and key per flush).")
    d.ts("Postgres rows", [(f"sum(rate(pg_stat_database_tup_inserted{{{W}}}[$__rate_interval]))", "inserted"),
                           (f"sum(rate(pg_stat_database_tup_updated{{{W}}}[$__rate_interval]))", "updated")], unit="short",
         desc="Postgres's view of the same writes: a new window inserts, later events of the window update.")
    d.table("Tables", [f'pg_stat_user_tables_n_live_tup{{{W}}}', f'pg_stat_user_tables_n_dead_tup{{{W}}}', f'pg_stat_user_tables_size_bytes{{{W}}}'],
            {"relname": "Table", "Value #A": "Rows", "Value #B": "Dead rows", "Value #C": "Size"}, units={"Size": "bytes"}, h=6,
            desc="Upserts update rows in place, which leaves dead row versions until autovacuum.")

    d.row("Processor logs")
    d.logs("Processor", f'{{{E}, node="processor"}}', h=10)
    return d


DASHBOARDS = {"environment": environment, "postgres": postgres, "kafka": kafka, "redis": redis, "etl": etl}


def main():
    for name, build in DASHBOARDS.items():
        path = os.path.join(OUT, name + ".json")
        with open(path, "w", newline="\n", encoding="utf-8") as f:
            json.dump(build().json(), f, indent=2)
            f.write("\n")
        print("wrote", os.path.normpath(path), file=sys.stderr)


if __name__ == "__main__":
    main()
