-- Runs once, when the pgdata volume is empty (standard postgres image behaviour).
CREATE TABLE visits (
    id         serial PRIMARY KEY,
    visited_at timestamptz NOT NULL DEFAULT now()
);
