-- +goose Up
CREATE TABLE aprol.engine_instances (
    endpoint text NOT NULL REFERENCES aprol.engine(endpoint),
    account_id text NOT NULL,
    uid text NOT NULL,
    state jsonb NOT NULL,
    PRIMARY KEY (endpoint, account_id, uid),
    CHECK (account_id <> '' AND uid <> '' AND
           state->>'accountId' IS NOT DISTINCT FROM account_id AND state->>'uid' IS NOT DISTINCT FROM uid)
);

INSERT INTO aprol.engine_instances(endpoint,account_id,uid,state)
SELECT endpoint,state->>'accountId',state->>'uid','{"emaFast":9,"emaSlow":21}'::jsonb || state FROM aprol.engine
WHERE coalesce(state->>'accountId','') <> '' OR coalesce(state->>'uid','') <> ''
   OR state @> '{"long":true}' OR state @> '{"pending":true}' OR state @> '{"running":true}';

ALTER TABLE aprol.engine DROP COLUMN state;
CREATE INDEX engine_events_instance ON aprol.engine_events(endpoint,(state->>'accountId'),(state->>'uid'),id DESC);

-- +goose Down
-- The scalar subquery deliberately fails if a connection has multiple instances.
ALTER TABLE aprol.engine ADD COLUMN state jsonb NOT NULL DEFAULT '{}';
UPDATE aprol.engine e SET state = coalesce(
    (SELECT i.state FROM aprol.engine_instances i WHERE i.endpoint=e.endpoint), '{}'::jsonb);
DROP INDEX aprol.engine_events_instance;
DROP TABLE aprol.engine_instances;
