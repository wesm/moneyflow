package replay_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/fixture"
	"github.com/wesm/moneyflow/internal/replay"
)

func TestStepperAndAffectedIDsMatchReferenceApplyAcrossMergesAndDeletes(t *testing.T) {
	t.Parallel()

	committed, err := fixture.CommittedProfile(fixture.Generate(20260820, 12))
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(committed.Merchants), 3)
	require.GreaterOrEqual(t, len(committed.Categories), 2)

	merchantA := committed.Merchants[0].ID
	merchantB := committed.Merchants[1].ID
	merchantC := committed.Merchants[2].ID
	categoryA := committed.Categories[0].ID
	categoryB := committed.Categories[1].ID

	// Pick one transaction belonging to merchantA (if any) or fall back to index 0,
	// delete it, then merge merchantA -> merchantB and merchantB -> merchantC.
	deletedTx := committed.Transactions[0].ID
	for _, tx := range committed.Transactions {
		if tx.MerchantID == merchantA {
			deletedTx = tx.ID
			break
		}
	}
	reassignedTx := committed.Transactions[len(committed.Transactions)-1].ID
	if reassignedTx == deletedTx {
		reassignedTx = committed.Transactions[1].ID
	}

	baseTime := time.Date(2026, time.August, 20, 12, 0, 0, 0, time.UTC)
	operations := []domain.Operation{
		{
			ID: "op-cat", Sequence: 1, Type: domain.OperationCategoryAssign,
			PayloadVersion: 1, CreatedRevision: 1, CreatedAt: baseTime,
			Targets:  []domain.EntityID{reassignedTx},
			Reassign: &domain.ReassignPayload{DestinationID: categoryB},
		},
		{
			ID: "op-del", Sequence: 2, Type: domain.OperationTransactionDelete,
			PayloadVersion: 1, CreatedRevision: 2, CreatedAt: baseTime.Add(time.Second),
			Targets:           []domain.EntityID{deletedTx},
			TransactionDelete: &domain.TransactionDeletePayload{},
		},
		{
			ID: "op-merge-1", Sequence: 3, Type: domain.OperationMerchantMerge,
			PayloadVersion: 1, CreatedRevision: 3, CreatedAt: baseTime.Add(2 * time.Second),
			Targets: []domain.EntityID{merchantA},
			Merge:   &domain.MergePayload{SourceID: merchantA, DestinationID: merchantB},
		},
		{
			ID: "op-merge-2", Sequence: 4, Type: domain.OperationMerchantMerge,
			PayloadVersion: 1, CreatedRevision: 4, CreatedAt: baseTime.Add(3 * time.Second),
			Targets: []domain.EntityID{merchantB},
			Merge:   &domain.MergePayload{SourceID: merchantB, DestinationID: merchantC},
		},
		{
			ID: "op-cat-merge", Sequence: 5, Type: domain.OperationCategoryMerge,
			PayloadVersion: 1, CreatedRevision: 5, CreatedAt: baseTime.Add(4 * time.Second),
			Targets: []domain.EntityID{categoryA},
			Merge:   &domain.MergePayload{SourceID: categoryA, DestinationID: categoryB},
		},
	}

	// Reference: sequential ApplyOperation + VisitAffectedByOperation.
	expectedAll := make(map[domain.EntityID]struct{})
	refState := committed.Clone()
	stepper := replay.NewStepper(committed)
	for index, op := range operations {
		var refIDs []domain.EntityID
		replay.VisitAffectedByOperation(refState, op, func(id domain.EntityID) bool {
			refIDs = append(refIDs, id)
			expectedAll[id] = struct{}{}
			return true
		})

		var stepIDs []domain.EntityID
		stepper.VisitAffected(op, func(id domain.EntityID) bool {
			stepIDs = append(stepIDs, id)
			return true
		})
		assert.ElementsMatch(t, refIDs, stepIDs, "operation %d (%s) affected mismatch", index, op.ID)

		if index >= 2 {
			_, stillAlive := stepper.Transaction(deletedTx)
			assert.False(t, stillAlive, "deleted transaction must stay absent in stepper")
			assert.NotContains(t, stepIDs, deletedTx, "deleted transaction must not be visited by later merges")
		}

		refNext, refErr := replay.ApplyOperation(refState, op)
		require.NoError(t, refErr)
		require.NoError(t, stepper.Apply(op))
		refState = refNext
	}

	gotAll := replay.AffectedTransactionIDs(committed, operations)
	assert.Equal(t, expectedAll, gotAll)
}
