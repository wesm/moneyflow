package app_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/fixture"
)

const editingReplayRows = 100_000

func TestBulkEditingPerformance100KReplay(t *testing.T) {
	if testing.Short() || os.Getenv("MONEYFLOW_SKIP_PERF") == "1" {
		t.Skip("performance smoke is skipped for short or instrumented test runs")
	}
	snapshot := editingPerformanceSnapshot(t)
	started := time.Now()
	effective, err := app.Replay(snapshot)
	require.NoError(t, err)
	_, err = app.BuildFoldPlan(effective, snapshot.Revision)
	require.NoError(t, err)
	duration := time.Since(started)
	t.Logf("100k replay and fold-plan build: %s", duration)
	require.Less(t, duration, time.Second)
}

func BenchmarkBulkReplay100K(b *testing.B) {
	snapshot := editingPerformanceSnapshot(b)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		effective, err := app.Replay(snapshot)
		if err != nil {
			b.Fatal(err)
		}
		if _, err = app.BuildFoldPlan(effective, snapshot.Revision); err != nil {
			b.Fatal(err)
		}
	}
}

func editingPerformanceSnapshot(tb testing.TB) domain.ProfileSnapshot {
	tb.Helper()
	committed, err := fixture.CommittedProfile(fixture.Generate(20260814, editingReplayRows))
	require.NoError(tb, err)
	targets := make([]domain.EntityID, len(committed.Transactions))
	for index := range committed.Transactions {
		targets[index] = committed.Transactions[index].ID
	}
	operation := domain.Operation{
		ID: "bulk_replay", Sequence: 1, Type: domain.OperationTransactionHide,
		PayloadVersion: 1, CreatedRevision: 1,
		CreatedAt: time.Date(2026, time.August, 14, 13, 0, 0, 0, time.UTC),
		Targets:   targets, HideToggle: &domain.HideTogglePayload{},
	}
	snapshot := domain.ProfileSnapshot{
		Revision: 2, Cursor: 1, Committed: committed, Journal: []domain.Operation{operation},
	}
	require.NoError(tb, snapshot.Validate())
	return snapshot
}

func BenchmarkAccountProjectionWithMerchantMergeJournal(b *testing.B) {
	service, revision := benchmarkMixedJournalService(b, 5_000, 40)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		projection, err := service.AccountProjection(b.Context(), app.AccountProjectionRequest{
			ExpectedRevision: revision,
			Partitions:       app.CollectionWindowRequest{Limit: 10},
		})
		if err != nil {
			b.Fatal(err)
		}
		if projection.Pending.ActiveOperations != 40 {
			b.Fatalf("expected 40 active operations, got %d", projection.Pending.ActiveOperations)
		}
	}
}

func BenchmarkReviewWithMerchantMergeJournal(b *testing.B) {
	service, revision := benchmarkMixedJournalService(b, 5_000, 40)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		review, err := service.Review(b.Context(), revision, app.ReviewWindow{Limit: 20, Preview: 3})
		if err != nil {
			b.Fatal(err)
		}
		if len(review.Operations) != 40 {
			b.Fatalf("expected 40 review operations, got %d", len(review.Operations))
		}
	}
}

func benchmarkMixedJournalService(tb testing.TB, rowCount, opCount int) (*app.Service, uint64) {
	tb.Helper()
	committed, err := fixture.CommittedProfile(fixture.Generate(20260814, rowCount))
	require.NoError(tb, err)
	require.GreaterOrEqual(tb, len(committed.Merchants), 3)
	require.GreaterOrEqual(tb, len(committed.Categories), 2)

	journal := make([]domain.Operation, 0, opCount)
	baseTime := time.Date(2026, time.August, 14, 13, 0, 0, 0, time.UTC)
	var revision uint64
	for index := range opCount - 1 {
		revision++
		tx := committed.Transactions[index]
		destCategory := committed.Categories[0].ID
		if tx.CategoryID == destCategory {
			destCategory = committed.Categories[1].ID
		}
		journal = append(journal, domain.Operation{
			ID: "cat_op_" + string(tx.ID), Sequence: int64(index + 1),
			Type: domain.OperationCategoryAssign, PayloadVersion: 1,
			CreatedRevision: revision, CreatedAt: baseTime.Add(time.Duration(index) * time.Second),
			Targets:  []domain.EntityID{tx.ID},
			Reassign: &domain.ReassignPayload{DestinationID: destCategory},
		})
	}
	revision++
	journal = append(journal, domain.Operation{
		ID: "merge_op", Sequence: int64(opCount),
		Type: domain.OperationMerchantMerge, PayloadVersion: 1,
		CreatedRevision: revision, CreatedAt: baseTime.Add(time.Duration(opCount) * time.Second),
		Targets: []domain.EntityID{committed.Merchants[0].ID},
		Merge:   &domain.MergePayload{SourceID: committed.Merchants[0].ID, DestinationID: committed.Merchants[1].ID},
	})
	snapshot := domain.ProfileSnapshot{
		Revision: revision + 1, Cursor: len(journal), Committed: committed, Journal: journal,
	}
	require.NoError(tb, snapshot.Validate())
	profileStore := &memoryProfile{snapshot: snapshot}
	service, err := app.NewProfileService(tb.Context(), profileStore)
	require.NoError(tb, err)
	return service, snapshot.Revision
}
