-- +goose Up
CREATE TABLE exchange_rates (
    currency_code VARCHAR(3) PRIMARY KEY REFERENCES currencies(code) ON DELETE RESTRICT,
    buy_rate NUMERIC(20,10) NOT NULL CHECK (buy_rate > 0),
    sell_rate NUMERIC(20,10) NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (sell_rate >= buy_rate),
    CHECK (currency_code <> 'TJS')
);

INSERT INTO exchange_rates (currency_code, buy_rate, sell_rate)
VALUES ('USD', 10.50, 10.60),
       ('RUB', 0.13, 0.14);

-- +goose Down
DROP TABLE exchange_rates;