package sqlite

import (
	"context"
	_ "embed"
	"log/slog"

	"golang.org/x/xerrors"

	"github.com/duck8823/traceary/application/queryservice"
	"github.com/duck8823/traceary/domain/model"
	"github.com/duck8823/traceary/domain/types"
)

//go:embed sql/select_settled_facts.sql
var selectSettledFactsQuery string

var _ queryservice.SettledFactQueryService = (*SessionRefinementDatasource)(nil)

// ListSettledFacts returns the facts already asked or decided for workspace.
func (d *SessionRefinementDatasource) ListSettledFacts(
	ctx context.Context,
	workspace types.Workspace,
) ([]string, error) {
	db, err := d.db.open(ctx)
	if err != nil {
		return nil, xerrors.Errorf("failed to open DB for settled facts: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			slog.Debug("failed to close resource", "error", err)
		}
	}()

	rows, err := db.QueryContext(ctx, selectSettledFactsQuery,
		workspace.String(), workspace.String(), model.AskedFactPrefix)
	if err != nil {
		return nil, xerrors.Errorf("failed to query settled facts: %w", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			slog.Debug("failed to close resource", "error", err)
		}
	}()

	var facts []string
	for rows.Next() {
		var isMemory bool
		var text string
		if err := rows.Scan(&isMemory, &text); err != nil {
			return nil, xerrors.Errorf("failed to scan settled fact: %w", err)
		}
		if isMemory {
			facts = append(facts, text)
			continue
		}
		_, asked := model.SplitAskedFacts(text)
		facts = append(facts, asked...)
	}
	if err := rows.Err(); err != nil {
		return nil, xerrors.Errorf("failed to iterate settled facts: %w", err)
	}
	return facts, nil
}
