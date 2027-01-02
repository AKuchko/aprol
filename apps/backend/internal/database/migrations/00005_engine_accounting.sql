-- +goose Up
CREATE TABLE aprol.engine_orders (
    endpoint text NOT NULL,
    account_id text NOT NULL,
    uid text NOT NULL,
    request_key text NOT NULL,
    broker_id text NOT NULL DEFAULT '',
    parent_stop_id text NOT NULL DEFAULT '',
    side text NOT NULL CHECK (side IN ('buy','sell')),
    purpose text NOT NULL,
    requested bigint NOT NULL CHECK (requested > 0),
    executed bigint NOT NULL CHECK (executed BETWEEN 0 AND requested),
    remaining bigint GENERATED ALWAYS AS (requested-executed) STORED,
    status text NOT NULL,
    amount_nano bigint NOT NULL DEFAULT 0,
    fees_nano bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (endpoint,account_id,request_key),
    FOREIGN KEY (endpoint,account_id,uid) REFERENCES aprol.engine_instances ON DELETE CASCADE
);
CREATE INDEX engine_orders_instance ON aprol.engine_orders(endpoint,account_id,uid,created_at);

CREATE TABLE aprol.engine_fills (
    endpoint text NOT NULL,
    account_id text NOT NULL,
    execution_id text NOT NULL,
    request_key text NOT NULL,
    lots bigint NOT NULL CHECK (lots >= 0),
    amount_nano bigint NOT NULL,
    fees_nano bigint NOT NULL,
    executed_at timestamptz NOT NULL,
    PRIMARY KEY (endpoint,account_id,execution_id),
    FOREIGN KEY (endpoint,account_id,request_key) REFERENCES aprol.engine_orders ON DELETE CASCADE
);

-- The old engine could hold exactly one lot. Verify its size and balance before trading.
UPDATE aprol.engine_instances SET state = state || jsonb_build_object('position',jsonb_build_object(
    'lots', CASE WHEN state @> '{"long":true}' THEN 1 ELSE 0 END,
    'verification', CASE WHEN state @> '{"long":true}' OR state @> '{"pending":true}'
                         THEN 'legacy' ELSE 'unchecked' END));

INSERT INTO aprol.engine_orders(endpoint,account_id,uid,request_key,broker_id,side,purpose,requested,executed,status)
SELECT endpoint,account_id,uid,state->>'requestId',coalesce(state->>'orderId',''),state->>'side',
       CASE WHEN state->>'side'='buy' THEN 'entry' ELSE 'exit' END,1,0,'legacy'
FROM aprol.engine_instances WHERE state @> '{"pending":true}' AND coalesce(state->>'requestId','')<>'';

INSERT INTO aprol.engine_orders(endpoint,account_id,uid,request_key,broker_id,side,purpose,requested,executed,status)
SELECT endpoint,account_id,uid,coalesce(nullif(state->>'stopRequestId',''),'legacy:'||(state->>'stopOrderId')),
       coalesce(state->>'stopOrderId',''),'sell','stop',1,0,coalesce(state->>'stopStatus','unknown')
FROM aprol.engine_instances
WHERE coalesce(state->>'stopRequestId','')<>'' OR coalesce(state->>'stopOrderId','')<>'';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS (SELECT 1 FROM aprol.engine_instances WHERE (state->'position'->>'lots')::bigint > 1)
 OR EXISTS (SELECT 1 FROM aprol.engine_orders WHERE requested > 1)
 OR EXISTS (SELECT 1 FROM aprol.engine_fills) THEN
    RAISE EXCEPTION 'Cannot downgrade without losing position or execution history';
 END IF;
END $$;
-- +goose StatementEnd
UPDATE aprol.engine_instances SET state=state-'position'-'order'-'stopOrder'-'stopChild';
DROP TABLE aprol.engine_fills;
DROP TABLE aprol.engine_orders;
