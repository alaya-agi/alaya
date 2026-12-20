package sqlite

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/alaya-agi/alaya/internal/application/cognitive"
	"github.com/alaya-agi/alaya/internal/domain/governance"
	"github.com/alaya-agi/alaya/migrations"
)

func TestUpdateProposalRequiresPending(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t, newTempDBPath(t), true)
	if _, err := Apply(ctx, db, migrations.FS, nil); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	store := NewCognitiveStore(db)

	created := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	p := governance.CognitiveProposal{
		ID:           "prop-1",
		ProposalType: governance.ProposalSeed,
		Payload:      json.RawMessage(`{"name":"n"}`),
		Status:       governance.ProposalPending,
		CreatedAt:    created,
		Metadata:     map[string]string{},
	}
	if err := store.Transaction(ctx, func(tx cognitive.Tx) error {
		return tx.CreateProposal(ctx, p)
	}); err != nil {
		t.Fatalf("CreateProposal: %v", err)
	}

	accepted := p
	if err := accepted.Approve(created.Add(time.Hour)); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := store.Transaction(ctx, func(tx cognitive.Tx) error {
		return tx.UpdateProposal(ctx, accepted)
	}); err != nil {
		t.Fatalf("UpdateProposal pending -> accepted: %v", err)
	}

	// A second review must not overwrite the decided proposal.
	rejected := accepted
	reviewed := created.Add(2 * time.Hour)
	rejected.Status = governance.ProposalRejected
	rejected.ReviewedAt = &reviewed
	err := store.Transaction(ctx, func(tx cognitive.Tx) error {
		return tx.UpdateProposal(ctx, rejected)
	})
	if !errors.Is(err, governance.ErrNotPending) {
		t.Fatalf("UpdateProposal non-pending error = %v, want governance.ErrNotPending", err)
	}
	got, err := store.GetProposal(ctx, p.ID)
	if err != nil {
		t.Fatalf("GetProposal: %v", err)
	}
	if got.Status != governance.ProposalAccepted {
		t.Errorf("proposal status = %q, want accepted", got.Status)
	}
	if got.ReviewedAt == nil || !got.ReviewedAt.Equal(created.Add(time.Hour)) {
		t.Errorf("proposal reviewed_at = %v, want %v", got.ReviewedAt, created.Add(time.Hour))
	}

	missing := p
	missing.ID = "prop-missing"
	err = store.Transaction(ctx, func(tx cognitive.Tx) error {
		return tx.UpdateProposal(ctx, missing)
	})
	if !errors.Is(err, cognitive.ErrNotFound) {
		t.Fatalf("UpdateProposal missing error = %v, want cognitive.ErrNotFound", err)
	}
}
