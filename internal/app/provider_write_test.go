package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/home"
	"github.com/wesm/moneyflow/internal/provider"
	"github.com/wesm/moneyflow/internal/store"
	"github.com/wesm/moneyflow/internal/store/sqlite"
)

func TestYNABWriteRenameFinalizesAndReopens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	paths, err := home.ResolveRoot(t.TempDir(), nil, "")
	require.NoError(t, err)
	handle, err := sqlite.Open(ctx, paths, sqlite.DefaultOptions)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, handle.Close()) })
	service, err := app.NewProfileService(ctx, handle)
	require.NoError(t, err)
	now := providerWriteTime()
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "ynab", RemoteID: "plan-a"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			contents, readErr := os.ReadFile(filepath.Join(paths.Root, "audit.jsonl"))
			assert.NoError(t, readErr)
			assert.Contains(t, string(contents), `"event":"provider_attempt"`)
			assert.Equal(t, provider.Some("New Payee"), update.MerchantName)
			return provider.TransactionUpdateResult{
				TransactionExternalID: update.TransactionExternalID,
				MerchantExternalID:    provider.Some("payee-created"), MerchantLabel: provider.Some("New Payee"),
			}, nil
		},
	}
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource:  &writeProviderSource{fakeProviderSource: reader, writer: writer},
		WriteSource: &writeProviderSource{fakeProviderSource: reader, writer: writer},
		Provider:    "ynab", Currency: "USD", Scale: 2, Renderer: "cli", InstanceID: "instance-ynab",
		Now: func() time.Time { return now },
	}))
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := handle.Load(ctx)
	require.NoError(t, err)
	merchantID := loaded.Committed.Transactions[0].MerchantID
	revision, err := handle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_ynab_rename", Type: domain.OperationMerchantLabel, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{merchantID},
		Label: &domain.LabelPayload{EntityID: merchantID, Label: "New Payee", CollisionKey: "new payee"},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	status, err := service.RunProviderWrite(ctx)
	require.NoError(t, err)
	assert.Empty(t, status.Phase)
	assertCompletedProviderWrite(t, status, now)
	assert.Equal(t, 1, writer.callCount())
	require.NoError(t, handle.Close())
	handle, err = sqlite.Open(ctx, paths, sqlite.DefaultOptions)
	require.NoError(t, err)
	service, err = app.NewProfileService(ctx, handle)
	require.NoError(t, err)
	status, err = service.ProviderWriteStatus(ctx)
	require.NoError(t, err)
	assertCompletedProviderWrite(t, status, now)
	loaded, err = handle.Load(ctx)
	require.NoError(t, err)
	assert.Empty(t, loaded.Journal)
	assert.Equal(t, merchantID, loaded.Committed.Transactions[0].MerchantID)
	assert.Equal(t, "New Payee", merchantLabelByID(t, loaded.Committed, merchantID))
	assert.Contains(t, loaded.Committed.ExternalIdentities, domain.ExternalIdentity{
		EntityType: domain.EntityKindMerchant, EntityID: merchantID,
		Namespace: "ynab/merchant", ExternalID: "payee-created",
	})
	state, err := handle.ProviderState(ctx)
	require.NoError(t, err)
	require.Len(t, state.Lineage, 1)
	assert.Equal(t, "ynab/merchant", state.Lineage[0].Namespace)
	assert.Equal(t, "merchant-example", state.Lineage[0].ExternalID)
	entries := readWriteAudit(t, filepath.Join(paths.Root, "audit.jsonl"))
	require.Equal(t, "provider_finalized", entries[len(entries)-1]["event"])
	var planned, acknowledged map[string]any
	for _, entry := range entries {
		switch entry["event"] {
		case "provider_planned":
			planned = entry
		case "provider_acknowledged":
			acknowledged = entry
		}
	}
	require.NotNil(t, planned)
	assert.Equal(t, []any{"operation_ynab_rename"}, planned["operation_ids"])
	assert.Equal(t, "Example Merchant", planned["before"].(map[string]any)["merchant_name"])
	assert.Equal(t, "New Payee", planned["requested"].(map[string]any)["merchant_name"])
	require.NotNil(t, acknowledged)
	assert.Equal(t, "payee-created", acknowledged["acknowledged"].(map[string]any)["merchant_external_id"])

	// A later edit must not inherit the previous write's completion record.
	_, err = handle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_ynab_later", Type: domain.OperationMerchantLabel, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{merchantID},
		Label: &domain.LabelPayload{EntityID: merchantID, Label: "Later Payee", CollisionKey: "later payee"},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	status, err = service.ProviderWriteStatus(ctx)
	require.NoError(t, err)
	assert.Zero(t, status.CompletedAt)
	assert.Zero(t, status.Total)
	assert.Zero(t, status.Completed)
}

func assertCompletedProviderWrite(t *testing.T, status app.ProviderWriteStatus, finished time.Time) {
	t.Helper()
	assert.Empty(t, status.Phase)
	assert.Equal(t, 1, status.Total)
	assert.Equal(t, 1, status.Completed)
	assert.Zero(t, status.Remaining)
	assert.True(t, finished.Equal(status.CompletedAt), "completed at %s", status.CompletedAt)
}

func readWriteAudit(t *testing.T, path string) []map[string]any {
	t.Helper()
	contents, err := os.ReadFile(path) // #nosec G304 -- Audit log belongs to this test's temporary synthetic profile.
	require.NoError(t, err)
	var entries []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(string(contents)), "\n") {
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		entries = append(entries, entry)
	}
	return entries
}

func TestYNABSplitCategoryEditIsRejectedBeforeJournalOrBatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	service, handle := newProviderRefreshService(t)
	now := providerWriteTime()
	snapshot := providerSnapshot(t, now, 2)
	snapshot.Transactions[0].SystemCategoryID = domain.SplitCategoryID
	snapshot.Transactions[0].CategoryExternalID = ""
	source := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "ynab", RemoteID: "plan-a"},
		snapshot: snapshot, fingerprint: "session-a",
	}
	runtime := app.ProviderRuntime{
		ReadSource: source, Provider: "ynab", Currency: "USD", Scale: 2,
		Renderer: "cli", InstanceID: "split-test", Now: func() time.Time { return now },
	}
	require.NoError(t, service.ConfigureProvider(runtime))
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := handle.Load(ctx)
	require.NoError(t, err)
	var splitID, ordinaryID, categoryID domain.EntityID
	for _, transaction := range loaded.Committed.Transactions {
		if transaction.ProviderID == snapshot.Transactions[0].ExternalID {
			splitID = transaction.ID
		} else {
			ordinaryID, categoryID = transaction.ID, transaction.CategoryID
		}
	}
	// A new service reads the persisted marker, not an adapter's in-memory cache.
	service, err = app.NewProfileService(ctx, handle)
	require.NoError(t, err)
	require.NoError(t, service.ConfigureProvider(runtime))
	request := app.MutationRequest{
		Action: app.ActionEditCategory, ExpectedRevision: loaded.Revision,
		State: detailViewState(), Selection: app.EmptySelection(),
		Target: &app.RowTarget{Kind: app.IdentityTransaction, Identity: string(splitID)},
		Input:  app.EditInput{Scope: app.EditScopeTransactions, DestinationID: categoryID},
	}
	_, err = service.Mutate(ctx, request)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "split")
	assert.Contains(t, err.Error(), "YNAB")
	unchanged, err := handle.Load(ctx)
	require.NoError(t, err)
	assert.Empty(t, unchanged.Journal)
	assert.Equal(t, loaded.Revision, unchanged.Revision)

	// An edit staged before a refresh identified the split must also fail at commit.
	targets := []domain.EntityID{splitID, ordinaryID}
	slices.Sort(targets)
	revision, err := handle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_split_category", Type: domain.OperationCategoryAssign,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets:  targets,
		Reassign: &domain.ReassignPayload{DestinationID: categoryID},
	})
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "split")
	state, err := handle.ProviderState(ctx)
	require.NoError(t, err)
	assert.Nil(t, state.Write)
}

func TestProviderWriteWorkerCapsConcurrencyAtFour(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 20, 0, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 8), fingerprint: "session-a",
	}
	started := make(chan struct{}, 8)
	release := make(chan struct{})
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			started <- struct{}{}
			<-release
			return provider.TransactionUpdateResult{
				TransactionExternalID: update.TransactionExternalID,
				Hidden:                provider.Some(update.Hidden.Value),
			}, nil
		},
	}
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	configureProviderRefreshService(t, service, source, now, "instance-concurrency")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	targets := make([]domain.EntityID, len(loaded.Committed.Transactions))
	for index := range loaded.Committed.Transactions {
		targets[index] = loaded.Committed.Transactions[index].ID
	}
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_write_many", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: targets,
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, runErr := service.RunProviderWrite(ctx)
		done <- runErr
	}()
	for range providerWriteConcurrencyForTest() {
		<-started
	}
	close(release)
	require.NoError(t, <-done)
	assert.Equal(t, 4, writer.maxConcurrency())
	assert.Equal(t, 8, writer.callCount())
}

func TestProviderWriteReservationIsOneShotAndProcessLocal(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 29, 12, 0, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-reservation")
	prepared := prepareOneHiddenProviderWrite(t, service, profileHandle, now)

	status, execution, err := service.ReserveProviderWriteExecution(ctx, prepared.Version)
	require.NoError(t, err)
	require.NotNil(t, execution)
	assert.Equal(t, store.WritePhaseWriting, status.Phase)
	active, competing, err := service.ReserveProviderWriteExecution(ctx, prepared.Version)
	require.NoError(t, err)
	assert.Nil(t, competing)
	assert.Equal(t, status.Version, active.Version)

	execution.Release()
	execution.Release()
	_, execution, err = service.ReserveProviderWriteExecution(ctx, prepared.Version)
	require.NoError(t, err)
	require.NotNil(t, execution)
	completed, err := execution.Run(ctx)
	require.NoError(t, err)
	assert.Empty(t, completed.Phase)
	assert.Equal(t, 1, writer.callCount())
	_, err = execution.Run(ctx)
	assertAppCode(t, err, app.AppInvalidOperation)
	assert.Equal(t, 1, writer.callCount(), "a one-shot execution must not resend work")
}

func TestProviderWriteReservationResumesPausedBatchBeforeReturning(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 29, 12, 5, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-resume-reservation")
	prepared := prepareOneHiddenProviderWrite(t, service, profileHandle, now)
	paused, err := service.PauseProviderWrite(ctx, prepared.Version)
	require.NoError(t, err)
	require.Equal(t, store.WritePhasePaused, paused.Phase)

	resumed, execution, err := service.ReserveProviderWriteExecution(ctx, paused.Version)
	require.NoError(t, err)
	require.NotNil(t, execution)
	assert.Equal(t, store.WritePhaseWriting, resumed.Phase)
	assert.Greater(t, resumed.Version, paused.Version)
	state, err := profileHandle.ProviderState(ctx)
	require.NoError(t, err)
	require.NotNil(t, state.Lease)
	assert.Equal(t, store.ProviderOperationWrite, state.Lease.Kind)
	assert.Equal(t, "instance-resume-reservation", state.Lease.OwnerID)
	assert.Equal(t, resumed.Version, state.Write.Version)
	assert.Zero(t, writer.callCount(), "reservation performs no provider I/O")
	execution.Release()
}

func TestProviderWriteReconcileRejectsStaleRevisionBeforeProviderWork(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 29, 12, 10, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: &scriptedProviderWriter{identity: reader.identity},
	}, now, "instance-stale-reconcile")
	prepared := prepareOneHiddenProviderWrite(t, service, profileHandle, now)
	before, err := profileHandle.ProviderState(ctx)
	require.NoError(t, err)
	require.NotNil(t, before.Write)

	_, err = service.StopAndReconcileProviderWrite(ctx, app.ProviderWriteReconcileRequest{
		ExpectedRevision: service.Revision() - 1, ExpectedVersion: prepared.Version,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	assertAppCode(t, err, app.AppRevisionConflict)
	after, err := profileHandle.ProviderState(ctx)
	require.NoError(t, err)
	assert.Equal(t, before.Refresh.Generation, after.Refresh.Generation)
	require.NotNil(t, after.Write)
	assert.Equal(t, before.Write.Version, after.Write.Version)
	assert.Equal(t, store.WritePhaseWriting, after.Write.Phase)
}

// A control that names an earlier batch must not act on the one that replaced it, even when both
// went through the same steps.
func TestProviderWriteControlsRefuseAReplacedBatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 29, 12, 15, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-replaced-batch")
	pause := func(prepared app.ProviderWriteStatus) app.ProviderWriteStatus {
		t.Helper()
		paused, err := service.PauseProviderWrite(ctx, prepared.Version)
		require.NoError(t, err)
		return paused
	}
	reconcile := func(version uint64) error {
		_, err := service.StopAndReconcileProviderWrite(ctx, app.ProviderWriteReconcileRequest{
			ExpectedVersion: version, State: app.DefaultViewState(), Selection: app.EmptySelection(),
		})
		return err
	}
	replaced := pause(prepareOneHiddenProviderWrite(t, service, profileHandle, now))
	require.NoError(t, reconcile(replaced.Version))

	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	_, err = service.Mutate(ctx, app.MutationRequest{
		Action: app.ActionToggleHidden, ExpectedRevision: service.Revision(),
		State: detailViewState(), Selection: app.EmptySelection(),
		Target: rowTarget(string(loaded.Committed.Transactions[0].ID)),
	})
	require.NoError(t, err)
	committed, err := service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: service.Revision(), ReviewedRevision: service.Revision(),
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	require.NotNil(t, committed.ProviderWrite)
	current := pause(*committed.ProviderWrite)

	_, err = service.ResumeProviderWrite(ctx, replaced.Version)
	assertProviderAppCode(t, err, provider.CodeWriteStale)
	assertProviderAppCode(t, reconcile(replaced.Version), provider.CodeWriteStale)
	_, err = service.PauseProviderWrite(ctx, replaced.Version)
	assertProviderAppCode(t, err, provider.CodeWriteStale)

	assert.Zero(t, writer.callCount())
	state, err := profileHandle.ProviderState(ctx)
	require.NoError(t, err)
	require.NotNil(t, state.Write)
	assert.Equal(t, current.Version, state.Write.Version)
	assert.Equal(t, store.WritePhasePaused, state.Write.Phase)
}

func prepareOneHiddenProviderWrite(
	t *testing.T,
	service *app.Service,
	profileHandle store.Profile,
	now time.Time,
) app.ProviderWriteStatus {
	t.Helper()
	ctx := context.Background()
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_reservation", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets:    []domain.EntityID{loaded.Committed.Transactions[0].ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	result, err := service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	require.NotNil(t, result.ProviderWrite)
	return *result.ProviderWrite
}

func TestProviderWriteHeartbeatRenewsLeaseDuringSlowRequest(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	base := time.Date(2026, time.August, 18, 20, 15, 0, 0, time.UTC)
	var clockMu sync.Mutex
	clockValue := base
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clockValue
	}
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, base, 1), fingerprint: "session-a",
	}
	started := make(chan struct{})
	release := make(chan struct{})
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			close(started)
			<-release
			return provider.TransactionUpdateResult{
				TransactionExternalID: update.TransactionExternalID,
				Hidden:                provider.Some(update.Hidden.Value),
			}, nil
		},
	}
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource: source, WriteSource: source,
		Provider: "monarch", Currency: "USD", Scale: 2,
		Renderer: "cli", InstanceID: "instance-heartbeat", Now: clock,
		Random: &incrementingReader{}, LeaseDuration: 60 * time.Millisecond,
		HeartbeatInterval: 10 * time.Millisecond,
	}))
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_write_heartbeat", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: base, Targets: []domain.EntityID{target.ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, runErr := service.RunProviderWrite(ctx)
		done <- runErr
	}()
	<-started
	clockMu.Lock()
	clockValue = base.Add(45 * time.Millisecond)
	clockMu.Unlock()
	// The update holds the write, and its lease, until release closes. Poll until a heartbeat
	// renews the lease from the advanced clock; a lease that disappears fails at once.
	for {
		state, err := profileHandle.ProviderState(ctx)
		require.NoError(t, err)
		require.NotNil(t, state.Lease)
		if state.Lease.ExpiresAt.After(base.Add(60 * time.Millisecond)) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	require.NoError(t, <-done)
}

func TestProviderWriteHeartbeatFailurePreservesCompletedRemoteResult(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, profileHandle := newProviderRefreshService(t)
	lost := make(chan struct{})
	wrapped := &heartbeatErrorProfile{Profile: profileHandle, lost: lost}
	service, err := app.NewProfileService(ctx, wrapped)
	require.NoError(t, err)
	base := time.Date(2026, time.August, 18, 20, 20, 0, 0, time.UTC)
	var clockMu sync.Mutex
	clockValue := base
	clock := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clockValue
	}
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, base, 1), fingerprint: "session-a",
	}
	started := make(chan struct{})
	release := make(chan struct{})
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			close(started)
			<-release
			return provider.TransactionUpdateResult{
				TransactionExternalID: update.TransactionExternalID,
				Hidden:                provider.Some(update.Hidden.Value),
			}, nil
		},
	}
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource: source, WriteSource: source,
		Provider: "monarch", Currency: "USD", Scale: 2,
		Renderer: "cli", InstanceID: "instance-heartbeat-loss", Now: clock,
		Random: &incrementingReader{}, LeaseDuration: 20 * time.Millisecond,
		HeartbeatInterval: 5 * time.Millisecond,
	}))
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_heartbeat_loss", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: base,
		Targets: []domain.EntityID{target.ID}, HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, runErr := service.RunProviderWrite(ctx)
		done <- runErr
	}()
	<-started
	clockMu.Lock()
	clockValue = base.Add(30 * time.Millisecond)
	clockMu.Unlock()
	<-lost
	close(release)
	require.NoError(t, <-done)
	persisted, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	require.Len(t, persisted.Committed.Transactions, 1)
	assert.True(t, persisted.Committed.Transactions[0].Hidden)
}

func TestProviderWriteHeartbeatErrorWithLiveLeaseNeverResendsAttemptedItem(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, profileHandle := newProviderRefreshService(t)
	wrapped := &heartbeatErrorProfile{
		Profile: profileHandle, failAt: 2, failed: make(chan struct{}),
	}
	service, err := app.NewProfileService(ctx, wrapped)
	require.NoError(t, err)
	now := time.Date(2026, time.August, 18, 20, 25, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	// A fetch longer than two heartbeats, as on a slow runner, renews the refresh lease too.
	reader.setFetchHook(func() error {
		time.Sleep(5 * time.Millisecond)
		return nil
	})
	started := make(chan struct{})
	var startedOnce sync.Once
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		updateContext: func(ctx context.Context, _ provider.TransactionUpdate) (
			provider.TransactionUpdateResult, error,
		) {
			if startedClosed := func() bool {
				select {
				case <-started:
					return true
				default:
					return false
				}
			}(); startedClosed {
				return provider.TransactionUpdateResult{}, provider.NewWriteFailure(provider.WriteRejected)
			}
			startedOnce.Do(func() { close(started) })
			<-ctx.Done()
			return provider.TransactionUpdateResult{}, ctx.Err()
		},
	}
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource: source, WriteSource: source,
		Provider: "monarch", Currency: "USD", Scale: 2,
		Renderer: "web", InstanceID: "instance-live-lease", Now: func() time.Time { return now },
		Random: &incrementingReader{}, LeaseDuration: time.Minute,
		HeartbeatInterval: time.Millisecond,
	}))
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation-live-lease", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{target.ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	<-started
	<-wrapped.failed
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionOutcomeUnknown, status.AttentionReason)
	assert.Equal(t, 1, writer.callCount())
	_, err = service.RunProviderWrite(ctx)
	require.Error(t, err)
	assert.Equal(t, 1, writer.callCount())
}

func TestPauseWaitsForInflightProviderResultsBeforeReleasingLease(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 20, 30, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 8), fingerprint: "session-a",
	}
	started := make(chan struct{}, providerWriteConcurrencyForTest())
	release := make(chan struct{})
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			started <- struct{}{}
			<-release
			return provider.TransactionUpdateResult{
				TransactionExternalID: update.TransactionExternalID,
				Hidden:                provider.Some(update.Hidden.Value),
			}, nil
		},
	}
	configureProviderRefreshService(
		t, service, &writeProviderSource{fakeProviderSource: reader, writer: writer},
		now, "instance-pause",
	)
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	targets := make([]domain.EntityID, len(loaded.Committed.Transactions))
	for index := range loaded.Committed.Transactions {
		targets[index] = loaded.Committed.Transactions[index].ID
	}
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation-pause", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: targets,
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	prepared, err := service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	require.NotNil(t, prepared.ProviderWrite)

	runDone := make(chan error, 1)
	go func() {
		_, runErr := service.RunProviderWrite(ctx)
		runDone <- runErr
	}()
	for range providerWriteConcurrencyForTest() {
		<-started
	}
	pauseDone := make(chan app.ProviderWriteStatus, 1)
	go func() {
		status, _ := service.PauseProviderWrite(ctx, prepared.ProviderWrite.Version)
		pauseDone <- status
	}()
	select {
	case <-pauseDone:
		t.Fatal("pause returned before in-flight provider calls completed")
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-runDone)
	paused := <-pauseDone
	assert.Equal(t, store.WritePhasePaused, paused.Phase)
	assert.Equal(t, providerWriteConcurrencyForTest(), paused.Completed)
	assert.Equal(t, providerWriteConcurrencyForTest(), writer.callCount())
}

func TestProviderWriteStatusTreatsExpiredLeaseAsOwnerless(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 20, 35, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	clock := now
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource: source, WriteSource: source,
		Provider: "monarch", Currency: "USD", Scale: 2,
		Renderer: "web", InstanceID: "instance-expired", Now: func() time.Time { return clock },
		Random: &incrementingReader{}, LeaseDuration: time.Minute,
	}))
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation-expired-owner", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{target.ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	clock = now.Add(2 * time.Minute)

	status, err := service.ProviderWriteStatus(ctx)
	require.NoError(t, err)
	assert.Empty(t, status.OwnerInstanceID)
	assert.Empty(t, status.OwnerRenderer)
}

func TestResumeProviderWriteParksClaimedItemWithLiveLeaseBeforeResend(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 20, 25, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			return provider.TransactionUpdateResult{
				TransactionExternalID: update.TransactionExternalID,
				Hidden:                provider.Some(update.Hidden.Value),
			}, nil
		},
	}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-recovery")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_claimed_before_crash", Type: domain.OperationTransactionHide,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets: []domain.EntityID{target.ID}, HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	writeState, err := profileHandle.ProviderWriteState(ctx)
	require.NoError(t, err)
	require.NotNil(t, writeState.Batch)
	claimed, err := profileHandle.ClaimProviderWriteItems(ctx, store.ClaimProviderWriteRequest{
		BatchID: writeState.Batch.ID, ExpectedVersion: writeState.Batch.Version,
		LeaseOwnerID: "instance-recovery", LeaseKind: store.ProviderOperationWrite,
		ObservedAt: now, Limit: 1,
	})
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	status, err := service.ResumeProviderWrite(ctx, writeState.Batch.Version)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionReconcileOnly, status.AttentionClass)
	assert.Equal(t, store.WriteAttentionOutcomeUnknown, status.AttentionReason)
	assert.Zero(t, writer.callCount(), "an item with an unknown prior outcome must not be resent")
}

func TestResumeProviderWriteDoesNotRetryIncompleteResponse(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 20, 26, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			return provider.TransactionUpdateResult{},
				provider.NewWriteFailure(provider.WriteResponseIncomplete)
		},
	}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-incomplete")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_incomplete_response", Type: domain.OperationTransactionHide,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets: []domain.EntityID{target.ID}, HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	parked, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	assert.Equal(t, store.WriteAttentionResponseIncomplete, parked.AttentionReason)
	assert.Equal(t, 1, writer.callCount())

	resumed, err := service.ResumeProviderWrite(ctx, parked.Version)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, resumed.Phase)
	assert.Equal(t, store.WriteAttentionReconcileOnly, resumed.AttentionClass)
	assert.Equal(t, store.WriteAttentionOutcomeUnknown, resumed.AttentionReason)
	assert.Equal(t, 1, writer.callCount(), "an incomplete response may already represent an applied update")
}

func TestResumeProviderWriteSerializesUncertainItemParkingWithLocalRunner(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, profileHandle := newProviderRefreshService(t)
	wrapped := &blockingResumeWriteProfile{
		Profile: profileHandle, started: make(chan struct{}), release: make(chan struct{}),
	}
	service, err := app.NewProfileService(ctx, wrapped)
	require.NoError(t, err)
	now := time.Date(2026, time.August, 18, 20, 27, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-concurrent-resume")
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_concurrent_resume", Type: domain.OperationTransactionHide,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets: []domain.EntityID{target.ID}, HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	writeState, err := profileHandle.ProviderWriteState(ctx)
	require.NoError(t, err)
	require.NotNil(t, writeState.Batch)
	claimed, err := profileHandle.ClaimProviderWriteItems(ctx, store.ClaimProviderWriteRequest{
		BatchID: writeState.Batch.ID, ExpectedVersion: writeState.Batch.Version,
		LeaseOwnerID: "instance-concurrent-resume", LeaseKind: store.ProviderOperationWrite,
		ObservedAt: now, Limit: 1,
	})
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.NoError(t, profileHandle.ReleaseProviderOperationLease(
		ctx, "instance-concurrent-resume", store.ProviderOperationWrite,
	))

	type resumeResult struct {
		status app.ProviderWriteStatus
		err    error
	}
	resumed := make(chan resumeResult, 1)
	go func() {
		status, resumeErr := service.ResumeProviderWrite(ctx, writeState.Batch.Version)
		resumed <- resumeResult{status: status, err: resumeErr}
	}()
	<-wrapped.started
	_, _ = service.RunProviderWrite(ctx)
	assert.Zero(t, writer.callCount(), "a local runner must not claim during resume and park")
	close(wrapped.release)
	result := <-resumed
	require.Error(t, result.err)
	assert.Equal(t, store.WritePhaseAttentionRequired, result.status.Phase)
	assert.Equal(t, store.WriteAttentionOutcomeUnknown, result.status.AttentionReason)
	assert.Zero(t, writer.callCount())
}

func TestPausePreventsClaimAfterRequestArrivesDuringLeaseRenewal(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, profileHandle := newProviderRefreshService(t)
	wrapped := &blockingWriteRenewProfile{
		Profile: profileHandle, started: make(chan struct{}), release: make(chan struct{}),
	}
	service, err := app.NewProfileService(ctx, wrapped)
	require.NoError(t, err)
	now := time.Date(2026, time.August, 18, 20, 27, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(
		t, service, &writeProviderSource{fakeProviderSource: reader, writer: writer},
		now, "instance-pause-renew",
	)
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation-pause-renew", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{target.ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	prepared, err := service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	require.NotNil(t, prepared.ProviderWrite)

	runDone := make(chan error, 1)
	go func() {
		_, runErr := service.RunProviderWrite(ctx)
		runDone <- runErr
	}()
	<-wrapped.started
	pauseDone := make(chan app.ProviderWriteStatus, 1)
	go func() {
		status, _ := service.PauseProviderWrite(ctx, prepared.ProviderWrite.Version)
		pauseDone <- status
	}()
	// Release the renewal only once the pause request is registered, so the claim that follows
	// sees it however long the pause goroutine took to start.
	for !service.ProviderWritePausePending() {
		require.Empty(t, pauseDone, "pause returned before it was registered")
		time.Sleep(time.Millisecond)
	}
	select {
	case <-pauseDone:
		t.Fatal("pause returned while the write lease renewal was blocked")
	default:
	}
	close(wrapped.release)
	require.NoError(t, <-runDone)
	paused := <-pauseDone
	assert.Equal(t, store.WritePhasePaused, paused.Phase)
	assert.Zero(t, writer.callCount(), "pause must prevent claims that have not started")
}

func TestProviderWriteWorkerParksAfterFiveUnavailableAttempts(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	paths, err := home.ResolveRoot(t.TempDir(), nil, "")
	require.NoError(t, err)
	profileHandle, err := sqlite.Open(ctx, paths, sqlite.DefaultOptions)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, profileHandle.Close()) })
	service, err := app.NewProfileService(ctx, profileHandle)
	require.NoError(t, err)
	now := time.Date(2026, time.August, 18, 20, 30, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			return provider.TransactionUpdateResult{}, provider.NewError(provider.CodeUnavailable)
		},
	}
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	sleeps := 0
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource: source, WriteSource: source,
		Provider: "monarch", Currency: "USD", Scale: 2,
		Renderer: "cli", InstanceID: "instance-retry", Now: func() time.Time { return now },
		Random: &incrementingReader{},
		Sleep: func(context.Context, time.Duration) error {
			sleeps++
			return nil
		},
	}))
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_write_retry", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{target.ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	var failure *app.AppError
	require.True(t, errors.As(err, &failure))
	assert.Equal(t, app.AppProviderWriteAttentionRequired, failure.Code)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionRetryable, status.AttentionClass)
	assert.Equal(t, store.WriteAttentionUnavailableExhausted, status.AttentionReason)
	assert.Equal(t, 5, writer.callCount())
	assert.Equal(t, 4, sleeps)
	var failedAttempts []float64
	for _, event := range readWriteAudit(t, filepath.Join(paths.Root, "audit.jsonl")) {
		if event["event"] == "provider_response" {
			assert.Equal(t, "failed", event["outcome"])
			assert.Equal(t, string(provider.CodeUnavailable), event["error_code"])
			failedAttempts = append(failedAttempts, event["attempt"].(float64))
		}
		assert.NotEqual(t, "provider_finalized", event["event"])
	}
	assert.Equal(t, []float64{1, 2, 3, 4, 5}, failedAttempts)

	writer.mu.Lock()
	writer.update = func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
		return provider.TransactionUpdateResult{
			TransactionExternalID: update.TransactionExternalID,
			Hidden:                provider.Some(update.Hidden.Value),
		}, nil
	}
	writer.mu.Unlock()
	transitioned, execution, err := service.ReserveProviderWriteExecution(ctx, status.Version)
	require.NoError(t, err, "explicit retryable attention must remain resumable")
	assert.Equal(t, store.WritePhaseWriting, transitioned.Phase)
	assert.Equal(t, 5, writer.callCount(), "the resume transition must not perform provider I/O")
	_, err = execution.Run(ctx)
	require.NoError(t, err)
	assert.Equal(t, 6, writer.callCount())
}

func TestProviderWritePersistsConcurrentSuccessBeforeParkingFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 20, 30, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 2), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			if update.TransactionExternalID == "transaction-0000" {
				return provider.TransactionUpdateResult{}, provider.NewWriteFailure(provider.WriteRejected)
			}
			return provider.TransactionUpdateResult{
				TransactionExternalID: update.TransactionExternalID,
				Hidden:                provider.Some(update.Hidden.Value),
			}, nil
		},
	}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-write")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	targets := []domain.EntityID{
		loaded.Committed.Transactions[0].ID, loaded.Committed.Transactions[1].ID,
	}
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_concurrent_outcomes", Type: domain.OperationTransactionHide,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets: targets, HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, 1, status.Completed)
	state, stateErr := profileHandle.ProviderWriteState(ctx)
	require.NoError(t, stateErr)
	assert.Len(t, state.Results, 1)
}

func TestProviderWriteConcurrentReconcileOnlyFailureWinsOverRetryableFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 20, 45, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 2), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(update provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			if update.TransactionExternalID == "transaction-0000" {
				return provider.TransactionUpdateResult{},
					provider.NewWriteFailure(provider.WriteResponseIncomplete)
			}
			return provider.TransactionUpdateResult{},
				provider.NewWriteFailure(provider.WriteOutcomeUnknown)
		},
	}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-failure-priority")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	targets := []domain.EntityID{
		loaded.Committed.Transactions[0].ID, loaded.Committed.Transactions[1].ID,
	}
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_failure_priority", Type: domain.OperationTransactionHide,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets: targets, HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionReconcileOnly, status.AttentionClass)
	assert.Equal(t, store.WriteAttentionOutcomeUnknown, status.AttentionReason)
}

func TestProviderWriteStopAndReconcileInstallsRemoteTruth(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	paths, err := home.ResolveRoot(t.TempDir(), nil, "")
	require.NoError(t, err)
	profileHandle, err := sqlite.Open(ctx, paths, sqlite.DefaultOptions)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, profileHandle.Close()) })
	service, err := app.NewProfileService(ctx, profileHandle)
	require.NoError(t, err)
	now := time.Date(2026, time.August, 18, 21, 0, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			return provider.TransactionUpdateResult{},
				provider.NewWriteFailure(provider.WriteTargetNotFound)
		},
	}
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	configureProviderRefreshService(t, service, source, now, "instance-reconcile")
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_write_reconcile", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{target.ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	prepared, err := service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	require.NotNil(t, prepared.ProviderWrite)
	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionReconcileOnly, status.AttentionClass)

	reader.setSnapshot(providerSnapshot(t, now.Add(time.Minute), 0))
	confirmation, err := service.StopAndReconcileProviderWrite(
		ctx,
		app.ProviderWriteReconcileRequest{
			ExpectedVersion: status.Version, State: app.DefaultViewState(),
			Selection: app.EmptySelection(),
		},
	)
	require.Error(t, err)
	assertAppCode(t, err, app.AppErrorCode(provider.CodeDeletionConfirmationRequired))
	assert.Equal(t, store.WritePhaseReconcileConfirmationRequired, confirmation.Status.Phase)
	assert.Equal(t, store.WriteResumeReconciling, confirmation.Status.ResumeTarget)
	require.NotEmpty(t, confirmation.ConfirmationToken)
	assert.Equal(t, now.Add(10*time.Minute), confirmation.ConfirmationExpiresAt)

	_, err = service.ResumeProviderWrite(ctx, confirmation.Status.Version)
	assertAppCode(t, err, app.AppErrorCode(provider.CodeWriteAttentionRequired))

	reconciled, err := service.ConfirmProviderWriteReconcile(
		ctx,
		app.ProviderWriteReconcileRequest{
			ExpectedVersion:   confirmation.Status.Version,
			ConfirmationToken: confirmation.ConfirmationToken,
			State:             app.DefaultViewState(), Selection: app.EmptySelection(),
		},
	)
	require.NoError(t, err)
	assert.Greater(t, reconciled.Generation, uint64(1))
	persisted, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	assert.Empty(t, persisted.Journal)
	assert.Empty(t, persisted.Committed.Transactions)
	providerState, err := profileHandle.ProviderState(ctx)
	require.NoError(t, err)
	assert.Nil(t, providerState.Write)
	entries := readWriteAudit(t, filepath.Join(paths.Root, "audit.jsonl"))
	require.Equal(t, "provider_reconciled", entries[len(entries)-1]["event"])
	var observedReconcile bool
	for _, entry := range entries {
		if entry["event"] == "provider_reconcile_intent" {
			observedReconcile = true
			assert.Equal(t, true, entry["reconciled"].(map[string]any)["deleted"])
		}
	}
	assert.True(t, observedReconcile)
}

func TestProviderWriteRestartsOwnerlessReconciliation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 21, 15, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		update: func(provider.TransactionUpdate) (provider.TransactionUpdateResult, error) {
			return provider.TransactionUpdateResult{},
				provider.NewWriteFailure(provider.WriteTargetNotFound)
		},
	}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-reconcile-restart")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_reconcile_restart", Type: domain.OperationTransactionHide,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets: []domain.EntityID{target.ID}, HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	require.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	writeState, err := profileHandle.ProviderWriteState(ctx)
	require.NoError(t, err)
	require.NotNil(t, writeState.Batch)

	reconciling, err := profileHandle.ResumeProviderWrite(ctx, store.ResumeProviderWriteRequest{
		BatchID: writeState.Batch.ID, ExpectedVersion: status.Version,
		Lease: store.ProviderOperationLease{
			OwnerID: "crashed-owner", Renderer: "web", Kind: store.ProviderOperationReconcile,
			ExpiresAt: now.Add(time.Minute),
		},
		ObservedAt: now,
	})
	require.NoError(t, err)
	require.NoError(t, profileHandle.ReleaseProviderOperationLease(
		ctx, "crashed-owner", store.ProviderOperationReconcile,
	))

	reconciled, err := service.StopAndReconcileProviderWrite(ctx, app.ProviderWriteReconcileRequest{
		ExpectedVersion: reconciling.Version, State: app.DefaultViewState(),
		Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	assert.Empty(t, reconciled.Status.Phase)
	state, err := profileHandle.ProviderState(ctx)
	require.NoError(t, err)
	assert.Nil(t, state.Write)
}

func providerWriteConcurrencyForTest() int { return 4 }

func TestProviderWriteCommitClearsNetNoopWithoutProviderWork(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"monarch", "ynab"} {
		for _, roundTrip := range []bool{false, true} {
			name := kind + "/same category"
			if roundTrip {
				name = kind + "/category round trip"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				paths, err := home.ResolveRoot(t.TempDir(), nil, "")
				require.NoError(t, err)
				handle, err := sqlite.Open(ctx, paths, sqlite.DefaultOptions)
				require.NoError(t, err)
				t.Cleanup(func() { require.NoError(t, handle.Close()) })
				service, err := app.NewProfileService(ctx, handle)
				require.NoError(t, err)
				now := providerWriteTime()
				imported := providerSnapshot(t, now, 1)
				imported.Categories = append(imported.Categories, domain.ImportEntity{
					Kind: domain.EntityKindCategory, ExternalID: "category-other",
					ParentExternalID: "group-example", Label: "Other Category",
				})
				source := &fakeProviderSource{
					identity: provider.ProfileIdentity{Kind: kind, RemoteID: "profile-example"},
					snapshot: imported, fingerprint: "session-a",
				}
				require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
					ReadSource: source, Provider: kind, Currency: "USD", Scale: 2,
					Renderer: "cli", InstanceID: "instance-noop", Now: func() time.Time { return now },
				}))
				_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
					Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
				})
				require.NoError(t, err)
				before, err := handle.Load(ctx)
				require.NoError(t, err)
				providerBefore, err := handle.ProviderState(ctx)
				require.NoError(t, err)
				target := before.Committed.Transactions[0]
				var otherCategory domain.EntityID
				for _, category := range before.Committed.Categories {
					if category.Label == "Other Category" {
						otherCategory = category.ID
					}
				}
				require.NotEmpty(t, otherCategory)
				destinations := []domain.EntityID{target.CategoryID}
				if roundTrip {
					destinations = append([]domain.EntityID{otherCategory}, destinations...)
				}
				// Leave an undone real edit to check that commit also discards the redo tail.
				destinations = append(destinations, otherCategory)
				for _, destination := range destinations {
					_, err = service.Mutate(ctx, app.MutationRequest{
						Action: app.ActionEditCategory, ExpectedRevision: service.Revision(),
						State: detailViewState(), Selection: app.EmptySelection(),
						Target: &app.RowTarget{Kind: app.IdentityTransaction, Identity: string(target.ID)},
						Input:  app.EditInput{Scope: app.EditScopeTransactions, DestinationID: destination},
					})
					require.NoError(t, err)
				}
				_, err = service.Undo(ctx, service.Revision())
				require.NoError(t, err)
				reviewed := service.Revision()
				committed, err := service.Commit(ctx, app.CommitRequest{
					ExpectedRevision: reviewed, ReviewedRevision: reviewed,
					State: app.DefaultViewState(), Selection: app.EmptySelection(),
				})
				require.NoError(t, err)
				assert.Nil(t, committed.ProviderWrite, "renderers must not start a write worker")
				assert.Greater(t, committed.Revision, reviewed)
				assert.Zero(t, committed.Pending.ActiveOperations)
				assert.Zero(t, committed.Pending.InactiveOperations)
				assert.Equal(t, 1, source.fetchCalls(), "commit must not refresh the provider")
				assert.Equal(t, 1, source.probeCalls(), "commit must not contact the provider")
				require.NoError(t, handle.Close())
				handle, err = sqlite.Open(ctx, paths, sqlite.DefaultOptions)
				require.NoError(t, err)
				_, err = app.NewProfileService(ctx, handle)
				require.NoError(t, err)
				after, err := handle.Load(ctx)
				require.NoError(t, err)
				assert.Empty(t, after.Journal)
				assert.Zero(t, after.Cursor)
				assert.Equal(t, before.Committed, after.Committed)
				effective, err := app.Replay(after)
				require.NoError(t, err)
				wantDrill := app.DrillInvalid
				if roundTrip {
					wantDrill = app.DrillEmpty
				}
				assert.Equal(t, wantDrill, app.ClassifyKnownDrill(effective, domain.DrillIdentity{
					Dimension: domain.DimensionCategory, Key: string(otherCategory), Currency: "USD", Scale: 2,
				}), "keep active edit history, but not the discarded redo tail")
				providerAfter, err := handle.ProviderState(ctx)
				require.NoError(t, err)
				assert.Nil(t, providerAfter.Write)
				assert.Nil(t, providerAfter.Lease)
				assert.Equal(t, providerBefore.Refresh, providerAfter.Refresh)
			})
		}
	}
}

func TestProviderWriteCommitPreparesRunsAndFinalizesAbsoluteUpdate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 19, 0, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
	}
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	configureProviderRefreshService(t, service, source, now, "instance-write")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	require.Len(t, loaded.Committed.Transactions, 1)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_write_hide", Type: domain.OperationTransactionHide, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{target.ID},
		HideToggle: &domain.HideTogglePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)

	prepared, err := service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	require.NotNil(t, prepared.ProviderWrite)
	assert.Equal(t, store.WritePhaseWriting, prepared.ProviderWrite.Phase)
	assert.Equal(t, 1, prepared.ProviderWrite.Total)

	_, err = service.Mutate(ctx, app.MutationRequest{
		Action: app.ActionToggleHidden, ExpectedRevision: service.Revision(),
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
		Target: &app.RowTarget{Kind: app.IdentityTransaction, Identity: string(target.ID)},
	})
	assertAppCode(t, err, app.AppProviderWriteInProgress)

	status, err := service.RunProviderWrite(ctx)
	require.NoError(t, err)
	assert.Empty(t, status.Phase)
	assert.Equal(t, 1, writer.callCount())
	persisted, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	assert.Empty(t, persisted.Journal)
	require.Len(t, persisted.Committed.Transactions, 1)
	assert.True(t, persisted.Committed.Transactions[0].Hidden)
	providerState, err := profileHandle.ProviderState(ctx)
	require.NoError(t, err)
	assert.Nil(t, providerState.Write)
	assert.Equal(t, now, providerState.Refresh.LastSuccess, "an acknowledged edit must preserve cache freshness")
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	assert.Equal(t, 1, reader.fetchCalls(), "saving an edit must not redownload history")
}

func TestProviderWriteDeleteRunsAndFinalizesAbsence(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name          string
		alreadyAbsent bool
	}{{name: "deleted"}, {name: "already absent", alreadyAbsent: true}} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			alreadyAbsent := test.alreadyAbsent
			ctx := context.Background()
			service, profileHandle := newProviderRefreshService(t)
			now := time.Date(2026, time.August, 18, 19, 10, 0, 0, time.UTC)
			reader := &fakeProviderSource{
				identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
				snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
			}
			writer := &scriptedProviderWriter{
				identity: reader.identity,
				delete: func(externalID string) (provider.TransactionDeleteResult, error) {
					return provider.TransactionDeleteResult{
						TransactionExternalID: externalID, AlreadyAbsent: alreadyAbsent,
					}, nil
				},
			}
			configureProviderRefreshService(t, service, &writeProviderSource{
				fakeProviderSource: reader, writer: writer,
			}, now, "instance-delete")
			_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
				Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
			})
			require.NoError(t, err)
			loaded, err := profileHandle.Load(ctx)
			require.NoError(t, err)
			require.Len(t, loaded.Committed.Transactions, 1)
			target := loaded.Committed.Transactions[0]
			revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
				ID: "operation_write_delete", Type: domain.OperationTransactionDelete,
				PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
				Targets:           []domain.EntityID{target.ID},
				TransactionDelete: &domain.TransactionDeletePayload{},
			})
			require.NoError(t, err)
			_, err = service.Refresh(ctx)
			require.NoError(t, err)
			prepared, err := service.Commit(ctx, app.CommitRequest{
				ExpectedRevision: revision, ReviewedRevision: revision,
				State: app.DefaultViewState(), Selection: app.EmptySelection(),
			})
			require.NoError(t, err)
			require.NotNil(t, prepared.ProviderWrite)
			assert.Equal(t, 1, prepared.ProviderWrite.Total)

			status, err := service.RunProviderWrite(ctx)
			require.NoError(t, err)
			assert.Empty(t, status.Phase)
			assert.Zero(t, writer.updateCallCount())
			assert.Equal(t, 1, writer.deleteCallCount())
			persisted, err := profileHandle.Load(ctx)
			require.NoError(t, err)
			assert.Empty(t, persisted.Journal)
			assert.Empty(t, persisted.Committed.Transactions)
			assert.Contains(t, persisted.Committed.ExternalIdentities, domain.ExternalIdentity{
				EntityType: domain.EntityKindTransaction, EntityID: target.ID,
				Namespace: "monarch/transaction", ExternalID: target.ProviderID,
			})
		})
	}
}

func TestResumeProviderWriteResendsClaimedDeleteButNotClaimedUpdate(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 19, 20, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-delete-recovery")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_claimed_delete", Type: domain.OperationTransactionDelete,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets:           []domain.EntityID{target.ID},
		TransactionDelete: &domain.TransactionDeletePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	writeState, err := profileHandle.ProviderWriteState(ctx)
	require.NoError(t, err)
	require.NotNil(t, writeState.Batch)
	claimed, err := profileHandle.ClaimProviderWriteItems(ctx, store.ClaimProviderWriteRequest{
		BatchID: writeState.Batch.ID, ExpectedVersion: writeState.Batch.Version,
		LeaseOwnerID: "instance-delete-recovery", LeaseKind: store.ProviderOperationWrite,
		ObservedAt: now, Limit: 1,
	})
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	assert.Equal(t, store.WriteItemDelete, claimed[0].Kind)
	require.NoError(t, profileHandle.ReleaseProviderOperationLease(
		ctx, "instance-delete-recovery", store.ProviderOperationWrite,
	))

	status, err := service.ResumeProviderWrite(ctx, writeState.Batch.Version)
	require.NoError(t, err)
	assert.Empty(t, status.Phase)
	assert.Equal(t, 1, writer.deleteCallCount())
	persisted, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	assert.Empty(t, persisted.Committed.Transactions)
}

func TestResumeProviderWriteDoesNotResendDeleteAtAttemptLimit(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 19, 25, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-delete-limit")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_delete_attempt_limit", Type: domain.OperationTransactionDelete,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets:           []domain.EntityID{loaded.Committed.Transactions[0].ID},
		TransactionDelete: &domain.TransactionDeletePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	writeState, err := profileHandle.ProviderWriteState(ctx)
	require.NoError(t, err)
	require.NotNil(t, writeState.Batch)
	for attempt := 0; attempt < 5; attempt++ {
		claimed, claimErr := profileHandle.ClaimProviderWriteItems(ctx, store.ClaimProviderWriteRequest{
			BatchID: writeState.Batch.ID, ExpectedVersion: writeState.Batch.Version,
			LeaseOwnerID: "instance-delete-limit", LeaseKind: store.ProviderOperationWrite,
			ObservedAt: now, Limit: 1,
		})
		require.NoError(t, claimErr)
		require.Len(t, claimed, 1)
		assert.Equal(t, attempt+1, claimed[0].AttemptCount)
	}
	require.NoError(t, profileHandle.ReleaseProviderOperationLease(
		ctx, "instance-delete-limit", store.ProviderOperationWrite,
	))

	status, err := service.ResumeProviderWrite(ctx, writeState.Batch.Version)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionReconcileOnly, status.AttentionClass)
	assert.Equal(t, store.WriteAttentionOutcomeUnknown, status.AttentionReason)
	assert.Zero(t, writer.deleteCallCount())
}

func TestProviderWriteDeleteUnknownOutcomeUsesBoundedResendBudget(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 19, 30, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		delete: func(string) (provider.TransactionDeleteResult, error) {
			return provider.TransactionDeleteResult{},
				provider.NewWriteFailure(provider.WriteOutcomeUnknown)
		},
	}
	sleeps := 0
	source := &writeProviderSource{fakeProviderSource: reader, writer: writer}
	require.NoError(t, service.ConfigureProvider(app.ProviderRuntime{
		ReadSource: source, WriteSource: source,
		Provider: "monarch", Currency: "USD", Scale: 2,
		Renderer: "cli", InstanceID: "instance-delete-retry", Now: func() time.Time { return now },
		Random: &incrementingReader{}, Sleep: func(context.Context, time.Duration) error {
			sleeps++
			return nil
		},
	}))
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_delete_unknown", Type: domain.OperationTransactionDelete,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets:           []domain.EntityID{loaded.Committed.Transactions[0].ID},
		TransactionDelete: &domain.TransactionDeletePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)

	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionReconcileOnly, status.AttentionClass)
	assert.Equal(t, store.WriteAttentionOutcomeUnknown, status.AttentionReason)
	assert.Equal(t, 5, writer.deleteCallCount())
	assert.Equal(t, 4, sleeps)
}

func TestProviderWriteDeleteStopAndReconcileAbandonsWholeFrozenPrefix(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 19, 40, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 2), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{
		identity: reader.identity,
		delete: func(externalID string) (provider.TransactionDeleteResult, error) {
			if externalID == transactionExternalID(0) {
				return provider.TransactionDeleteResult{TransactionExternalID: externalID}, nil
			}
			return provider.TransactionDeleteResult{},
				provider.NewWriteFailure(provider.WriteRejected)
		},
	}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-delete-reconcile")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	require.Len(t, loaded.Committed.Transactions, 2)
	targets := []domain.EntityID{
		loaded.Committed.Transactions[0].ID,
		loaded.Committed.Transactions[1].ID,
	}
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_delete_reconcile", Type: domain.OperationTransactionDelete,
		PayloadVersion: 1, CreatedRevision: loaded.Revision, CreatedAt: now,
		Targets: targets, TransactionDelete: &domain.TransactionDeletePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	status, err := service.RunProviderWrite(ctx)
	require.Error(t, err)
	assert.Equal(t, store.WritePhaseAttentionRequired, status.Phase)
	assert.Equal(t, store.WriteAttentionReconcileOnly, status.AttentionClass)
	assert.Equal(t, 1, status.Completed)

	remote := providerSnapshot(t, now.Add(time.Minute), 2)
	remote.Transactions = append([]domain.ImportTransaction(nil), remote.Transactions[1])
	reader.setSnapshot(remote)
	reconciled, err := service.StopAndReconcileProviderWrite(ctx, app.ProviderWriteReconcileRequest{
		ExpectedVersion: status.Version, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	assert.Empty(t, reconciled.Status.Phase)
	persisted, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	assert.Empty(t, persisted.Journal, "the complete frozen prefix is abandoned")
	require.Len(t, persisted.Committed.Transactions, 1)
	assert.Equal(t, transactionExternalID(1), persisted.Committed.Transactions[0].ProviderID)
	assert.Contains(t, persisted.Committed.ExternalIdentities, domain.ExternalIdentity{
		EntityType: domain.EntityKindTransaction, EntityID: targets[0],
		Namespace: "monarch/transaction", ExternalID: transactionExternalID(0),
	})
}

func TestProviderWriteVacuousMerchantLabelFoldsLocallyThenRefreshRestoresProviderLabel(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 18, 19, 50, 0, 0, time.UTC)
	reader := &fakeProviderSource{
		identity: provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"},
		snapshot: providerSnapshot(t, now, 1), fingerprint: "session-a",
	}
	writer := &scriptedProviderWriter{identity: reader.identity}
	configureProviderRefreshService(t, service, &writeProviderSource{
		fakeProviderSource: reader, writer: writer,
	}, now, "instance-vacuous-label")
	_, err := service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	loaded, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	target := loaded.Committed.Transactions[0]
	merchantID := target.MerchantID
	label := "Locally Renamed Merchant"
	collisionKey, err := domain.CollisionKey(label)
	require.NoError(t, err)
	revision, err := profileHandle.Append(ctx, loaded.Revision, domain.Operation{
		ID: "operation_vacuous_label", Type: domain.OperationMerchantLabel, PayloadVersion: 1,
		CreatedRevision: loaded.Revision, CreatedAt: now, Targets: []domain.EntityID{merchantID},
		Label: &domain.LabelPayload{EntityID: merchantID, Label: label, CollisionKey: collisionKey},
	})
	require.NoError(t, err)
	revision, err = profileHandle.Append(ctx, revision, domain.Operation{
		ID: "operation_vacuous_delete", Type: domain.OperationTransactionDelete,
		PayloadVersion: 1, CreatedRevision: revision, CreatedAt: now,
		Targets:           []domain.EntityID{target.ID},
		TransactionDelete: &domain.TransactionDeletePayload{},
	})
	require.NoError(t, err)
	_, err = service.Refresh(ctx)
	require.NoError(t, err)
	_, err = service.Commit(ctx, app.CommitRequest{
		ExpectedRevision: revision, ReviewedRevision: revision,
		State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	_, err = service.RunProviderWrite(ctx)
	require.NoError(t, err)
	committed, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	assert.Equal(t, label, merchantLabelByID(t, committed.Committed, merchantID))
	assert.Empty(t, committed.Committed.Transactions)

	reader.setSnapshot(providerSnapshot(t, now.Add(time.Minute), 0))
	_, err = service.RefreshProvider(ctx, app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	})
	require.NoError(t, err)
	refreshed, err := profileHandle.Load(ctx)
	require.NoError(t, err)
	assert.Equal(t, "Example Merchant", merchantLabelByID(t, refreshed.Committed, merchantID))
}

func merchantLabelByID(
	t *testing.T,
	profile domain.CommittedProfile,
	merchantID domain.EntityID,
) string {
	t.Helper()
	for _, merchant := range profile.Merchants {
		if merchant.ID == merchantID {
			return merchant.Label
		}
	}
	t.Fatalf("merchant was not retained")
	return ""
}

func TestProviderWriteFinalizationUsesProviderOverridesAsTruth(t *testing.T) {
	t.Parallel()

	snapshot := providerWriteProfile(t)
	snapshot.Journal = []domain.Operation{
		providerWriteOperation("operation-category", 1, domain.OperationCategoryAssign,
			[]domain.EntityID{"transaction_a"}, nil, nil,
			&domain.ReassignPayload{DestinationID: "category_b"}, nil),
		providerWriteOperation("operation-hide", 2, domain.OperationTransactionHide,
			[]domain.EntityID{"transaction_a"}, nil, nil, nil, &domain.HideTogglePayload{}),
	}
	snapshot.Cursor = 2
	plan, err := app.BuildProviderWritePlan(store.PrepareProviderWriteInputs{
		Snapshot: snapshot, ProviderState: providerWriteState(), ProposedBatchID: "batch-a",
		ProposedItemIDs: []string{"item-a"}, ObservedAt: providerWriteTime(),
	})
	require.NoError(t, err)
	category := "category-provider-a"
	hidden := false
	final, err := app.BuildProviderWriteFinalization(store.FinalizeProviderWriteInputs{
		Snapshot: snapshot, ProviderState: providerWriteState(),
		WriteState: store.ProviderWriteState{
			Batch: &store.WriteBatch{
				ID: "batch-a", Phase: store.WritePhaseReconciling, Version: 2,
				FrozenOperationCount: 2, TotalItems: 1, CompletedItems: 1, OverrideCount: 2,
			},
			Items: plan.Items,
			Results: []store.WriteResult{{
				Kind: store.WriteItemUpdate, ItemID: "item-a", TransactionExternalID: "2",
				CategoryExternalID: &category, Hidden: &hidden, OverrideCount: 2,
				RecordedAt: providerWriteTime(),
			}},
		},
		ObservedAt: providerWriteTime(),
	})
	require.NoError(t, err)
	require.Len(t, final.Effective.Transactions, 2)
	assert.Equal(t, domain.EntityID("category_a"), final.Effective.Transactions[0].CategoryID)
	assert.False(t, final.Effective.Transactions[0].Hidden)
	assert.Equal(t, 2, final.Summary.OverrideCount)
}

type writeProviderSource struct {
	*fakeProviderSource
	writer *scriptedProviderWriter
}

func (source *writeProviderSource) Writer(
	_ context.Context,
	_ bool,
) (provider.Writer, provider.SessionFingerprint, error) {
	return source.writer, source.fingerprint, nil
}

type scriptedProviderWriter struct {
	readback      func(context.Context, string, domain.Date) (provider.TransactionUpdateResult, error)
	mu            sync.Mutex
	identity      provider.ProfileIdentity
	calls         []provider.TransactionUpdate
	active        int
	maximum       int
	update        func(provider.TransactionUpdate) (provider.TransactionUpdateResult, error)
	updateContext func(context.Context, provider.TransactionUpdate) (
		provider.TransactionUpdateResult, error,
	)
	deleteCalls   []string
	delete        func(string) (provider.TransactionDeleteResult, error)
	deleteContext func(context.Context, string) (provider.TransactionDeleteResult, error)
}

func (writer *scriptedProviderWriter) ReadTransaction(ctx context.Context, id string, date domain.Date) (provider.TransactionUpdateResult, error) {
	if writer.readback == nil {
		return provider.TransactionUpdateResult{}, provider.NewError(provider.CodeWriteUnsupported)
	}
	return writer.readback(ctx, id, date)
}

func (writer *scriptedProviderWriter) ProbeIdentity(context.Context) (provider.ProfileIdentity, error) {
	return writer.identity, nil
}

func (writer *scriptedProviderWriter) UpdateTransaction(
	ctx context.Context,
	update provider.TransactionUpdate,
) (provider.TransactionUpdateResult, error) {
	writer.mu.Lock()
	writer.calls = append(writer.calls, update)
	writer.active++
	writer.maximum = max(writer.maximum, writer.active)
	callback := writer.update
	contextCallback := writer.updateContext
	writer.mu.Unlock()
	defer func() {
		writer.mu.Lock()
		writer.active--
		writer.mu.Unlock()
	}()
	if contextCallback != nil {
		return contextCallback(ctx, update)
	}
	if callback != nil {
		return callback(update)
	}
	result := provider.TransactionUpdateResult{TransactionExternalID: update.TransactionExternalID}
	if update.MerchantName.Present {
		result.MerchantExternalID = provider.Some("merchant-example")
		result.MerchantLabel = provider.Some(update.MerchantName.Value)
	}
	if update.CategoryExternalID.Present {
		result.CategoryExternalID = provider.Some(update.CategoryExternalID.Value)
	}
	if update.Hidden.Present {
		result.Hidden = provider.Some(update.Hidden.Value)
	}
	return result, nil
}

func (writer *scriptedProviderWriter) DeleteTransaction(
	ctx context.Context,
	externalID string,
) (provider.TransactionDeleteResult, error) {
	writer.mu.Lock()
	writer.deleteCalls = append(writer.deleteCalls, externalID)
	writer.active++
	writer.maximum = max(writer.maximum, writer.active)
	callback := writer.delete
	contextCallback := writer.deleteContext
	writer.mu.Unlock()
	defer func() {
		writer.mu.Lock()
		writer.active--
		writer.mu.Unlock()
	}()
	if contextCallback != nil {
		return contextCallback(ctx, externalID)
	}
	if callback != nil {
		return callback(externalID)
	}
	return provider.TransactionDeleteResult{TransactionExternalID: externalID}, nil
}

type heartbeatErrorProfile struct {
	store.Profile
	mu sync.Mutex
	// writeRenewals counts write-lease renewals only; failAt names the one that fails.
	writeRenewals int
	failAt        int
	failed        chan struct{}
	lost          chan struct{}
	// beforeFail, when set, runs against the wrapped profile just before the renewal fails.
	beforeFail func(store.Profile)
}

type blockingWriteRenewProfile struct {
	store.Profile
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

type blockingResumeWriteProfile struct {
	store.Profile
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (profile *blockingResumeWriteProfile) ResumeProviderWrite(
	ctx context.Context,
	request store.ResumeProviderWriteRequest,
) (store.WriteBatch, error) {
	batch, err := profile.Profile.ResumeProviderWrite(ctx, request)
	if err != nil {
		return store.WriteBatch{}, err
	}
	profile.once.Do(func() { close(profile.started) })
	select {
	case <-ctx.Done():
		return store.WriteBatch{}, ctx.Err()
	case <-profile.release:
		return batch, nil
	}
}

func (profile *blockingWriteRenewProfile) RenewProviderOperationLease(
	ctx context.Context,
	owner string,
	kind store.ProviderOperationKind,
	expiresAt time.Time,
	observedAt time.Time,
) (bool, error) {
	if kind == store.ProviderOperationWrite {
		profile.once.Do(func() { close(profile.started) })
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-profile.release:
		}
	}
	return profile.Profile.RenewProviderOperationLease(ctx, owner, kind, expiresAt, observedAt)
}

func (profile *heartbeatErrorProfile) RenewProviderOperationLease(
	ctx context.Context,
	owner string,
	kind store.ProviderOperationKind,
	expiresAt time.Time,
	observedAt time.Time,
) (bool, error) {
	if kind != store.ProviderOperationWrite {
		return profile.Profile.RenewProviderOperationLease(ctx, owner, kind, expiresAt, observedAt)
	}
	profile.mu.Lock()
	profile.writeRenewals++
	call := profile.writeRenewals
	profile.mu.Unlock()
	if call == profile.failAt {
		if profile.beforeFail != nil {
			profile.beforeFail(profile.Profile)
		}
		close(profile.failed)
		return false, errors.New("synthetic heartbeat storage failure")
	}
	renewed, err := profile.Profile.RenewProviderOperationLease(ctx, owner, kind, expiresAt, observedAt)
	if !renewed {
		profile.mu.Lock()
		if profile.lost != nil {
			close(profile.lost)
			profile.lost = nil
		}
		profile.mu.Unlock()
	}
	return renewed, err
}

func (writer *scriptedProviderWriter) callCount() int {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return len(writer.calls) + len(writer.deleteCalls)
}

func (writer *scriptedProviderWriter) updateCallCount() int {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return len(writer.calls)
}

func (writer *scriptedProviderWriter) deleteCallCount() int {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return len(writer.deleteCalls)
}

func (writer *scriptedProviderWriter) maxConcurrency() int {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return writer.maximum
}

func TestProjectionOnlyReconcileAnswersFromLocalData(t *testing.T) {
	t.Parallel()

	service, profileHandle := newProviderRefreshService(t)
	now := time.Date(2026, time.August, 29, 15, 0, 0, 0, time.UTC)
	identity := provider.ProfileIdentity{Kind: "monarch", RemoteID: "subscription-example"}
	source := &fakeProviderSource{
		identity: identity, snapshot: providerSnapshot(t, now, 3), fingerprint: "session-a",
	}
	configureProviderRefreshService(t, service, source, now, "projection-instance")
	refresh := app.ProviderRefreshRequest{
		Manual: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
	}
	_, err := service.RefreshProvider(t.Context(), refresh)
	require.NoError(t, err)
	// Another process refreshes the profile, so this service's copy of the data is out of date.
	other, err := app.NewProfileService(t.Context(), profileHandle)
	require.NoError(t, err)
	later := now.Add(time.Minute)
	configureProviderRefreshService(t, other, &fakeProviderSource{
		identity: identity, snapshot: providerSnapshot(t, later, 4), fingerprint: "session-a",
	}, later, "other-instance")
	changed, err := other.RefreshProvider(t.Context(), refresh)
	require.NoError(t, err)
	window := app.WindowRequest{Limit: 2}
	want, err := other.ProjectView(app.DefaultViewState(), app.EmptySelection(), window)
	require.NoError(t, err)

	// The profile has no write batch, so a reconcile that read the provider would fail.
	projected, err := service.StopAndReconcileProviderWrite(t.Context(),
		app.ProviderWriteReconcileRequest{
			ProjectionOnly: true, State: app.DefaultViewState(), Selection: app.EmptySelection(),
			Window: window,
		})

	require.NoError(t, err)
	assert.Equal(t, 1, source.fetchCalls())
	assert.Equal(t, changed.Revision, projected.Revision)
	assert.Equal(t, app.SelectionPreserved, projected.SelectionDisposition)
	assert.Equal(t, want, projected.Projection)
}
