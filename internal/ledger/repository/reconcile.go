package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rakhshon-mirzoev/bank-core/internal/infrastructure/postgres"
	"github.com/rakhshon-mirzoev/bank-core/internal/ledger/model"
)

func (r *LedgerRepository) BalanceMismatches(ctx context.Context) ([]model.Mismatch, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		WITH posted AS (
			SELECT la.customer_account_id AS account_id,
				   sum(CASE WHEN e.side = la.normal_side THEN e.amount_minor ELSE -e.amount_minor END)::bigint AS total
			FROM ledger_entries e
			JOIN ledger_accounts la ON la.id = e.ledger_account_id
			WHERE la.customer_account_id IS NOT NULL
			GROUP BY la.customer_account_id
		)
		SELECT a.id AS account_id,
			   a.balance_minor_units AS balance_minor,
			   COALESCE(p.total, 0) AS posted_minor
		FROM accounts a
		LEFT JOIN posted p ON p.account_id = a.id
		WHERE a.balance_minor_units <> COALESCE(p.total, 0)
		ORDER BY a.id
	`)
	if err != nil {
		return nil, fmt.Errorf("find balance mismatches: %w", err)
	}

	mismatches, err := pgx.CollectRows(rows, pgx.RowToStructByName[model.Mismatch])
	if err != nil {
		return nil, fmt.Errorf("collect balance mismatches: %w", err)
	}
	return mismatches, nil
}

func (r *LedgerRepository) BrokenOperations(ctx context.Context) ([]int64, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		WITH posted AS (
			SELECT t.financial_operation_id AS operation_id, la.customer_account_id AS account_id,
				   e.side, e.amount_minor
			FROM ledger_transactions t
			JOIN ledger_entries e ON e.ledger_transaction_id = t.id
			JOIN ledger_accounts la ON la.id = e.ledger_account_id
			WHERE la.customer_account_id IS NOT NULL
		)
		SELECT fo.id
		FROM financial_operations fo
		LEFT JOIN posted gave ON gave.operation_id = fo.id AND gave.side = 'debit'
			AND gave.account_id = fo.source_account_id AND gave.amount_minor = fo.source_amount_minor
		LEFT JOIN posted got ON got.operation_id = fo.id AND got.side = 'credit'
			AND got.account_id = fo.destination_account_id AND got.amount_minor = fo.destination_amount_minor
		WHERE fo.status = 'completed'
			AND (got.operation_id IS NULL
				OR (fo.source_account_id IS NOT NULL AND gave.operation_id IS NULL))
		ORDER BY fo.id
	`)
	if err != nil {
		return nil, fmt.Errorf("find broken operations: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, fmt.Errorf("collect broken operations: %w", err)
	}
	return ids, nil
}

func (r *LedgerRepository) UnbalancedCurrencies(ctx context.Context) ([]string, error) {
	rows, err := postgres.Executor(ctx, r.pool).Query(ctx, `
		SELECT la.currency_code
		FROM ledger_entries e
		JOIN ledger_accounts la ON la.id = e.ledger_account_id
		GROUP BY la.currency_code
		HAVING sum(CASE WHEN e.side = 'debit' THEN e.amount_minor ELSE -e.amount_minor END) <> 0
		ORDER BY la.currency_code
	`)
	if err != nil {
		return nil, fmt.Errorf("find unbalanced currencies: %w", err)
	}
	currencies, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("collect unbalanced currencies: %w", err)
	}
	return currencies, nil
}
