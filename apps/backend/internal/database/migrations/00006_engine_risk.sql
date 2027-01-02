-- +goose Up
CREATE TABLE aprol.engine_risk (
    endpoint text NOT NULL REFERENCES aprol.engine(endpoint) ON DELETE CASCADE,
    account_id text NOT NULL,
    limits jsonb NOT NULL DEFAULT '{"TradeBPS":100,"PortfolioBPS":500,"InstrumentBPS":2000,
        "DailyLossBPS":300,"WeeklyLossBPS":600,"DrawdownBPS":1000,"MaxPositions":10,"MaxConsecutiveLosses":3}',
    fee_bps integer NOT NULL DEFAULT 10 CHECK (fee_bps BETWEEN 0 AND 10000),
    slippage_bps integer NOT NULL DEFAULT 10 CHECK (slippage_bps BETWEEN 0 AND 10000),
    halted boolean NOT NULL DEFAULT false,
    losses integer NOT NULL DEFAULT 0 CHECK (losses >= 0),
    equity jsonb NOT NULL DEFAULT '{}',
    PRIMARY KEY (endpoint, account_id)
);

CREATE TABLE aprol.engine_risk_events (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    actor text NOT NULL DEFAULT current_user,
    previous jsonb,
    current_state jsonb NOT NULL
);

-- +goose StatementBegin
CREATE FUNCTION aprol.log_engine_risk() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' OR OLD IS DISTINCT FROM NEW THEN
        INSERT INTO aprol.engine_risk_events(previous,current_state) VALUES (to_jsonb(OLD),to_jsonb(NEW));
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER engine_risk_log AFTER INSERT OR UPDATE ON aprol.engine_risk
    FOR EACH ROW EXECUTE FUNCTION aprol.log_engine_risk();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT FROM aprol.engine_risk_events) THEN
        RAISE EXCEPTION 'Cannot downgrade without losing risk settings and locks';
    END IF;
END;
$$;
-- +goose StatementEnd
DROP TABLE aprol.engine_risk, aprol.engine_risk_events;
DROP FUNCTION aprol.log_engine_risk();
