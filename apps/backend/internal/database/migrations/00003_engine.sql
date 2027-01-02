-- +goose Up
CREATE TABLE aprol.engine (
    endpoint text PRIMARY KEY,
    state jsonb NOT NULL DEFAULT '{}'
);

CREATE TABLE aprol.engine_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    endpoint text NOT NULL REFERENCES aprol.engine(endpoint),
    created_at timestamptz NOT NULL DEFAULT now(),
    state jsonb NOT NULL
);
CREATE INDEX engine_events_recent ON aprol.engine_events(endpoint, id DESC);

-- +goose Down
DROP TABLE aprol.engine_events;
DROP TABLE aprol.engine;
