package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/provider"
	profilereplay "github.com/wesm/moneyflow/internal/replay"
	"github.com/wesm/moneyflow/internal/store"
)

const (
	providerWriteConcurrency = 4
	providerWriteAttempts    = 5
)

// ProviderWriteStatus is the credential-blind, counts-only write projection shared by renderers.
type ProviderWriteStatus struct {
	BatchID         string
	Phase           store.WriteBatchPhase
	ResumeTarget    store.WriteResumeTarget
	Version         uint64
	Generation      uint64
	AttentionClass  store.WriteAttentionClass
	AttentionReason store.WriteAttentionReason
	Total           int
	Completed       int
	Failed          int
	Remaining       int
	Overrides       int
	CompletedAt     time.Time // Set only while the last completed write is the current revision.
	// CompletedRevision is the revision the last completed write committed. Later revisions
	// keep it, so a client that last saw a batch running can tell that the batch finished.
	CompletedRevision uint64
	NextEligible      time.Time
	OwnerRenderer     string
	OwnerInstanceID   string
	PreparedRevision  uint64
	SessionChanged    bool
	// SessionCheckErr says why the saved provider session could not be inspected while the
	// batch waits for a reconnect; SessionChanged is false then. It is for the operator log.
	SessionCheckErr error
	CanCheckOutcome bool // Bounded readback can resolve or retry this batch.
	AuditWarning    string
	// RunFailure says why the last background run stopped while the batch still reads as
	// writing or reconciling; nil otherwise.
	RunFailure *ProviderWriteRunFailure
}

// ProviderWriteRunFailure is the public reason a background provider-write run stopped
// without parking its batch, so the batch looks active until its lease expires.
type ProviderWriteRunFailure struct {
	Code   string
	Detail string
}

// ProviderWriteReconcileRequest preserves renderer state while abandoning a failed batch.
type ProviderWriteReconcileRequest struct {
	ExpectedRevision  uint64
	ExpectedVersion   uint64
	ConfirmationToken string
	State             ViewState
	Selection         SelectionValue
	Window            WindowRequest
	// ProjectionOnly answers the request's view from local data without reading the provider or
	// changing the batch, as a reconcile that another caller already settled does.
	ProjectionOnly bool
}

// ProviderWriteResult is the renderer-neutral result of authoritative stop-and-reconcile.
type ProviderWriteResult struct {
	Revision             uint64
	Generation           uint64
	Status               ProviderWriteStatus
	Selection            SelectionValue
	SelectionDisposition SelectionDisposition
	Projection           WebProjection
	ConfirmationToken    string
	// ConfirmationExpiresAt is when ConfirmationToken stops being accepted, or zero without one.
	ConfirmationExpiresAt time.Time
}

// ProviderWriteExecution is one process-local reservation for an already-authorized durable
// write transition. Run or Release consumes it exactly once.
type ProviderWriteExecution struct {
	mu       sync.Mutex
	service  *Service
	runtime  *providerRuntimeState
	consumed bool
}

// Run advances the reserved durable batch until it completes or parks.
func (execution *ProviderWriteExecution) Run(ctx context.Context) (ProviderWriteStatus, error) {
	if execution == nil || execution.service == nil || execution.runtime == nil {
		return ProviderWriteStatus{}, newAppError(
			AppInvalidOperation, 0, errors.New("provider write execution is unavailable"),
		)
	}
	execution.mu.Lock()
	if execution.consumed {
		execution.mu.Unlock()
		return ProviderWriteStatus{}, newAppError(
			AppInvalidOperation, execution.service.Revision(),
			errors.New("provider write execution was already consumed"),
		)
	}
	execution.consumed = true
	execution.mu.Unlock()
	defer execution.runtime.endProviderWriteRun()
	execution.service.setWriteRunFailure(nil)
	batchID, batchErr := execution.service.activeWriteBatchID(ctx)
	defer func() {
		if recovered := recover(); recovered != nil {
			failure, ok := recovered.(*ProviderWritePanic)
			if !ok {
				failure = captureProviderWritePanic(recovered)
			}
			if batchErr == nil && batchID != "" {
				execution.service.recordWriteRunFailure(ctx, execution.runtime.instanceID, batchID, failure)
			}
			panic(failure)
		}
	}()
	status, err := execution.service.runProviderWriteOwned(ctx, execution.runtime)
	if err != nil && batchErr == nil && batchID != "" {
		execution.service.recordWriteRunFailure(ctx, execution.runtime.instanceID, batchID, err)
	}
	return status, err
}

func (service *Service) activeWriteBatchID(ctx context.Context) (string, error) {
	state, err := service.profile.ProviderState(ctx)
	if err != nil || state.Write == nil {
		return "", err
	}
	return state.Write.ID, nil
}

// stoppedWriteRun is a run failure together with the batch and lease the run left behind.
type stoppedWriteRun struct {
	batchID string
	version uint64
	lease   *store.ProviderOperationLease
	failure *ProviderWriteRunFailure
}

// recordWriteRunFailure ties the failure to the batch as the stopped run left it. The run started
// on batchID as owner; when the batch is another one now, or another process holds its lease, the
// batch is no longer this run's, and nothing is recorded. Nothing is recorded either when the state
// cannot be read, because the failure could not be told apart from later runs.
func (service *Service) recordWriteRunFailure(
	ctx context.Context,
	owner string,
	batchID string,
	err error,
) {
	state, stateErr := service.profile.ProviderState(context.WithoutCancel(ctx))
	if stateErr != nil || state.Write == nil || state.Write.ID != batchID ||
		(state.Lease != nil && state.Lease.OwnerID != owner) {
		return
	}
	stopped := &stoppedWriteRun{
		batchID: state.Write.ID, version: state.Write.Version, failure: writeRunFailure(err),
	}
	if state.Lease != nil {
		lease := *state.Lease
		stopped.lease = &lease
	}
	service.setWriteRunFailure(stopped)
}

func (service *Service) setWriteRunFailure(stopped *stoppedWriteRun) {
	service.mu.Lock()
	defer service.mu.Unlock()
	service.writeRunFailure = stopped
}

// stuckWriteRunFailure reports the last run failure only while the batch still reads as active
// and is the same batch, at the same version, under the same lease the stopped run left. A parked
// batch already carries its own reason, and a batch another process resumed is that run's work.
func (service *Service) stuckWriteRunFailure(state store.ProviderState) *ProviderWriteRunFailure {
	if state.Write == nil {
		return nil
	}
	phase := state.Write.Phase
	if phase != store.WritePhaseWriting && phase != store.WritePhaseReconciling {
		return nil
	}
	service.mu.RLock()
	stopped := service.writeRunFailure
	service.mu.RUnlock()
	if stopped == nil || stopped.batchID != state.Write.ID || stopped.version != state.Write.Version ||
		!sameProviderOperationLease(stopped.lease, state.Lease) {
		return nil
	}
	return stopped.failure
}

func sameProviderOperationLease(left, right *store.ProviderOperationLease) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.OwnerID == right.OwnerID && left.Renderer == right.Renderer &&
		left.Kind == right.Kind && left.ExpiresAt.Equal(right.ExpiresAt)
}

// writeRunFailure keeps only the public detail of an application error; any other cause reaches
// only the interface's log.
func writeRunFailure(err error) *ProviderWriteRunFailure {
	var application *AppError
	if errors.As(err, &application) {
		return &ProviderWriteRunFailure{Code: string(application.Code), Detail: application.Detail}
	}
	return &ProviderWriteRunFailure{
		Code: "internal_error", Detail: "The provider write stopped before it finished.",
	}
}

// Release consumes a reservation without starting provider work.
func (execution *ProviderWriteExecution) Release() {
	if execution == nil || execution.runtime == nil {
		return
	}
	execution.mu.Lock()
	if execution.consumed {
		execution.mu.Unlock()
		return
	}
	execution.consumed = true
	execution.mu.Unlock()
	execution.runtime.endProviderWriteRun()
}

type providerWriteConfirmation struct {
	owner            string
	expiresAt        time.Time
	batchID          string
	batchVersion     uint64
	generation       uint64
	remoteProfileID  string
	candidate        domain.ImportSnapshot
	proposedIDs      map[string]domain.EntityID
	proposedSuffixes map[string]string
}

// ProviderWriteStatus returns the durable write state without provider I/O.
func (service *Service) ProviderWriteStatus(ctx context.Context) (ProviderWriteStatus, error) {
	service.interactions.Lock()
	defer service.interactions.Unlock()
	if service.profile == nil {
		return ProviderWriteStatus{}, newAppError(
			AppInvalidOperation, service.Revision(), errors.New("provider write requires a profile"),
		)
	}
	state, err := service.profile.ProviderState(ctx)
	if err != nil {
		return ProviderWriteStatus{}, mapAppError(err, service.Revision())
	}
	status, err := service.writeStatusOf(ctx, state, nil)
	if err != nil {
		return ProviderWriteStatus{}, err
	}
	status.AuditWarning = service.completionAuditWarning()
	status.RunFailure = service.stuckWriteRunFailure(state)
	if status.Phase == store.WritePhaseReconnectRequired {
		if runtime, runtimeErr := service.requireProviderRuntime(); runtimeErr == nil {
			if runtime.writeSource != nil {
				status.SessionChanged, status.SessionCheckErr = runtime.writeSource.Changed(
					runtime.currentFingerprint(),
				)
			}
		}
	}
	return status, nil
}

func providerWriteStatusFromState(state store.ProviderState) ProviderWriteStatus {
	if state.Write == nil {
		// The completion record outlives the batch; any later revision supersedes it.
		if !state.LastWrite.CompletedAt.IsZero() &&
			state.LastWrite.CommittedRevision == state.Revision {
			return completedProviderWriteStatus(state.LastWrite, state.Refresh.Generation)
		}
		return ProviderWriteStatus{
			Generation:        state.Refresh.Generation,
			CompletedRevision: state.LastWrite.CommittedRevision,
		}
	}
	status := ProviderWriteStatus{
		BatchID: state.Write.ID,
		Phase:   state.Write.Phase, ResumeTarget: state.Write.ResumeTarget,
		Version: state.Write.Version, Generation: state.Refresh.Generation,
		AttentionClass: state.Write.AttentionClass, AttentionReason: state.Write.AttentionReason,
		Total: state.Write.TotalItems, Completed: state.Write.CompletedItems,
		Failed: state.Write.FailedItems, Overrides: state.Write.OverrideCount,
		NextEligible: state.Write.NextEligible, PreparedRevision: state.Write.PreparedRevision,
	}
	status.Remaining = max(0, status.Total-status.Completed)
	if state.Lease != nil {
		status.OwnerRenderer = state.Lease.Renderer
		status.OwnerInstanceID = state.Lease.OwnerID
	}
	return status
}

func completedProviderWriteStatus(
	summary store.LastWriteSummary, generation uint64,
) ProviderWriteStatus {
	return ProviderWriteStatus{
		Generation: generation, CompletedAt: summary.CompletedAt, Total: summary.ItemCount,
		Completed: summary.ItemCount, Overrides: summary.OverrideCount,
		CompletedRevision: summary.CommittedRevision,
	}
}

func clearExpiredProviderWriteOwner(
	status *ProviderWriteStatus,
	state store.ProviderState,
	now time.Time,
) {
	if state.Lease != nil && !state.Lease.ExpiresAt.After(now) {
		status.OwnerRenderer = ""
		status.OwnerInstanceID = ""
	}
}

func (service *Service) prepareProviderWrite(
	ctx context.Context,
	snapshot EffectiveSnapshot,
	request CommitRequest,
) (ProviderWriteStatus, uint64, error) {
	runtime, err := service.requireProviderRuntime()
	if err != nil {
		return ProviderWriteStatus{}, snapshot.Revision, err
	}
	state, err := service.consistentProviderState(ctx)
	if err != nil {
		return ProviderWriteStatus{}, snapshot.Revision, mapAppError(err, snapshot.Revision)
	}
	count, err := CountProviderWriteItems(store.PrepareProviderWriteInputs{
		Snapshot: domain.ProfileSnapshot{
			Revision: snapshot.Revision, Cursor: snapshot.Cursor,
			Committed: snapshot.Committed, Journal: snapshot.Journal, KnownDrills: snapshot.KnownDrills,
		},
		ProviderState: state,
	})
	if err != nil {
		return ProviderWriteStatus{}, snapshot.Revision, providerWriteAppError(err, snapshot.Revision)
	}
	if count > 0 && runtime.writeSource == nil {
		return ProviderWriteStatus{}, snapshot.Revision, providerWriteAppError(provider.NewError(provider.CodeWriteUnsupported), snapshot.Revision)
	}
	batchID, err := domain.NewOperationID(runtime.random)
	if err != nil {
		return ProviderWriteStatus{}, snapshot.Revision, newAppError(AppStoreError, snapshot.Revision, err)
	}
	itemIDs := make([]string, count)
	for index := range itemIDs {
		itemIDs[index], err = domain.NewOperationID(runtime.random)
		if err != nil {
			return ProviderWriteStatus{}, snapshot.Revision, newAppError(AppStoreError, snapshot.Revision, err)
		}
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	prepared, err := service.profile.PrepareProviderWrite(ctx, store.PrepareProviderWriteRequest{
		ExpectedRevision: request.ExpectedRevision, ReviewedRevision: request.ReviewedRevision,
		ExpectedGeneration: state.Refresh.Generation,
		Lease: store.ProviderOperationLease{
			OwnerID: runtime.instanceID, Renderer: runtime.renderer,
			Kind: store.ProviderOperationWrite, ExpiresAt: now.Add(runtime.leaseDuration),
		},
		ProposedBatchID: batchID, ProposedItemIDs: itemIDs, ObservedAt: now,
	}, BuildProviderWritePlan)
	if prepared.Batch.ID == "" {
		err = service.reloadAfterAuditedCommit(ctx, prepared.Revision, err)
	} else if err == nil {
		err = service.reloadExpected(ctx, prepared.Revision)
	}
	if err != nil {
		if reason, ok := store.InvalidOperationReasonOf(err); ok &&
			reason == store.InvalidOperationProviderRefreshLease {
			return ProviderWriteStatus{}, snapshot.Revision, providerWriteAppError(
				provider.NewError(provider.CodeRefreshInProgress), snapshot.Revision,
			)
		}
		return ProviderWriteStatus{}, snapshot.Revision, service.refreshAfterFailure(ctx, err, snapshot.Revision)
	}
	if prepared.Batch.ID == "" {
		return ProviderWriteStatus{
			Generation: state.Refresh.Generation, AuditWarning: service.completionAuditWarning(),
		}, prepared.Revision, nil
	}
	return providerWriteStatusFromState(store.ProviderState{
		Refresh: state.Refresh,
		Write:   &prepared.Batch,
		Lease: &store.ProviderOperationLease{
			OwnerID: runtime.instanceID, Renderer: runtime.renderer,
			Kind: store.ProviderOperationWrite, ExpiresAt: now.Add(runtime.leaseDuration),
		},
	}), prepared.Revision, nil
}

// ReserveProviderWriteExecution performs the authoritative resume transition and reserves the
// single process-local worker. Explicit resume can first read an uncertain transaction
// to verify whether another attempt is needed. A nil execution with a nil error means there is
// nothing to run: another local worker already owns the reservation, or the profile has no write
// batch. A batch that cannot run, such as one with a stale version or one that parked, returns an
// error and a nil execution.
func (service *Service) ReserveProviderWriteExecution(
	ctx context.Context,
	expectedVersion uint64,
) (ProviderWriteStatus, *ProviderWriteExecution, error) {
	runtime, err := service.requireProviderRuntime()
	if err != nil {
		return ProviderWriteStatus{}, nil, err
	}
	if !runtime.beginProviderWriteRun() {
		status, statusErr := service.writeStatus(ctx, nil)
		return status, nil, statusErr
	}
	reserved := true
	defer func() {
		if reserved {
			runtime.endProviderWriteRun()
		}
	}()

	writeState, err := service.profile.ProviderWriteState(ctx)
	if err != nil || writeState.Batch == nil {
		status, statusErr := service.writeStatus(ctx, err)
		return status, nil, statusErr
	}
	batch := writeState.Batch.Clone()
	if expectedVersion != 0 && batch.Version != expectedVersion {
		status, statusErr := service.writeStatus(ctx, provider.NewError(provider.CodeWriteStale))
		return status, nil, statusErr
	}
	providerState, err := service.profile.ProviderState(ctx)
	if err != nil {
		return ProviderWriteStatus{}, nil, mapAppError(err, service.Revision())
	}
	readbackVerified := false
	if expectedVersion != 0 && batch.Phase == store.WritePhaseAttentionRequired &&
		batch.AttentionClass == store.WriteAttentionReconcileOnly &&
		batch.AttentionReason == store.WriteAttentionOutcomeUnknown &&
		batch.ResumeTarget == store.WriteResumeWriting {
		writeState, err = service.verifyUnknownProviderWrites(ctx, runtime, writeState, providerState)
		if err != nil {
			status, statusErr := service.writeStatus(ctx, err)
			return status, nil, statusErr
		}
		batch = *writeState.Batch
		providerState.Lease = nil
		readbackVerified = true
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	leaseOwned := providerState.Lease != nil &&
		providerState.Lease.OwnerID == runtime.instanceID &&
		providerState.Lease.Kind == store.ProviderOperationWrite &&
		providerState.Lease.ExpiresAt.After(now)
	allowAttemptedRetry := readbackVerified || providerWritePhaseAllowsAttemptedRetry(batch)
	activeOwned := leaseOwned && (batch.Phase == store.WritePhaseWriting ||
		(batch.Phase == store.WritePhaseReconciling &&
			batch.ResumeTarget == store.WriteResumeWriting))
	transitionRequired := !activeOwned
	if batch.Phase == store.WritePhaseAttentionRequired &&
		batch.AttentionClass != store.WriteAttentionRetryable {
		status, statusErr := service.writeStatus(
			ctx, provider.NewError(provider.CodeWriteAttentionRequired),
		)
		return status, nil, statusErr
	}
	if batch.ResumeTarget != store.WriteResumeWriting {
		status, statusErr := service.writeStatus(
			ctx, provider.NewError(provider.CodeWriteAttentionRequired),
		)
		return status, nil, statusErr
	}
	if transitionRequired {
		resumed, resumeErr := service.profile.ResumeProviderWrite(
			ctx, store.ResumeProviderWriteRequest{
				BatchID: batch.ID, ExpectedVersion: batch.Version,
				Lease: store.ProviderOperationLease{
					OwnerID: runtime.instanceID, Renderer: runtime.renderer,
					Kind:      store.ProviderOperationWrite,
					ExpiresAt: now.Add(runtime.leaseDuration),
				},
				ObservedAt: now,
			},
		)
		if resumeErr != nil {
			status, statusErr := service.writeStatus(
				ctx, mapAppError(resumeErr, service.Revision()),
			)
			return status, nil, statusErr
		}
		batch = resumed
		providerState.Lease = &store.ProviderOperationLease{
			OwnerID: runtime.instanceID, Renderer: runtime.renderer,
			Kind: store.ProviderOperationWrite, ExpiresAt: now.Add(runtime.leaseDuration),
		}
	}
	if _, exhausted := firstExhaustedPendingWriteItem(writeState.Items); exhausted &&
		!allowAttemptedRetry {
		status, parkErr := service.parkProviderWriteFailure(
			ctx, runtime, batch, "", provider.NewWriteFailure(provider.WriteOutcomeUnknown),
		)
		return status, nil, parkErr
	}
	if _, attempted := firstAttemptedPendingUpdateItem(writeState.Items); attempted &&
		!allowAttemptedRetry {
		status, parkErr := service.parkProviderWriteFailure(
			ctx, runtime, batch, "", provider.NewWriteFailure(provider.WriteOutcomeUnknown),
		)
		return status, nil, parkErr
	}
	providerState.Write = &batch
	status := providerWriteStatusFromState(providerState)
	execution := &ProviderWriteExecution{service: service, runtime: runtime}
	reserved = false
	return status, execution, nil
}

// RunProviderWrite advances one durable batch until it completes or reaches a parked phase.
func (service *Service) RunProviderWrite(ctx context.Context) (ProviderWriteStatus, error) {
	status, execution, err := service.ReserveProviderWriteExecution(ctx, 0)
	if err != nil || execution == nil {
		return status, err
	}
	return execution.Run(ctx)
}

func (service *Service) runProviderWriteOwned(
	ctx context.Context,
	runtime *providerRuntimeState,
) (ProviderWriteStatus, error) {
	state, err := service.profile.ProviderWriteState(ctx)
	if err != nil {
		return ProviderWriteStatus{}, mapAppError(err, service.Revision())
	}
	if state.Batch == nil {
		return ProviderWriteStatus{}, nil
	}
	batch := *state.Batch
	providerState, stateErr := service.profile.ProviderState(ctx)
	if stateErr != nil {
		return ProviderWriteStatus{}, mapAppError(stateErr, service.Revision())
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	leaseOwned := providerState.Lease != nil && providerState.Lease.OwnerID == runtime.instanceID &&
		providerState.Lease.ExpiresAt.After(now)
	if !leaseOwned && batch.ResumeTarget == store.WriteResumeWriting &&
		(batch.Phase == store.WritePhaseWriting ||
			(batch.Phase == store.WritePhaseReconciling && batch.CompletedItems == batch.TotalItems)) {
		resumed, resumeErr := service.profile.ResumeProviderWrite(ctx, store.ResumeProviderWriteRequest{
			BatchID: batch.ID, ExpectedVersion: batch.Version,
			Lease: store.ProviderOperationLease{
				OwnerID: runtime.instanceID, Renderer: runtime.renderer,
				Kind: store.ProviderOperationWrite, ExpiresAt: now.Add(runtime.leaseDuration),
			},
			ObservedAt: now,
		})
		if resumeErr != nil {
			return service.writeStatus(ctx, mapAppError(resumeErr, service.Revision()))
		}
		batch = resumed
		if _, exhausted := firstExhaustedPendingWriteItem(state.Items); exhausted {
			return service.parkProviderWriteFailure(
				ctx, runtime, batch, "", provider.NewWriteFailure(provider.WriteOutcomeUnknown),
			)
		}
		if _, attempted := firstAttemptedPendingUpdateItem(state.Items); attempted {
			return service.parkProviderWriteFailure(
				ctx, runtime, batch, "", provider.NewWriteFailure(provider.WriteOutcomeUnknown),
			)
		}
	}
	if batch.Phase == store.WritePhaseReconciling &&
		batch.ResumeTarget == store.WriteResumeWriting {
		return service.finalizeProviderWrite(ctx, runtime, batch)
	}
	if batch.Phase != store.WritePhaseWriting {
		return service.writeStatus(ctx, providerErrorForWritePhase(batch.Phase))
	}

	if runtime.writeSource == nil {
		return service.writeStatus(ctx, provider.NewError(provider.CodeWriteUnsupported))
	}
	writer, fingerprint, err := runtime.writeSource.Writer(ctx, runtime.takeForceReload())
	if err != nil {
		return service.parkProviderWriteFailure(ctx, runtime, batch, fingerprint, err)
	}
	identity, err := writer.ProbeIdentity(ctx)
	if err != nil {
		writer, fingerprint, identity, err = service.reloadProviderWriter(ctx, runtime, fingerprint, err)
		if err != nil {
			return service.parkProviderWriteFailure(ctx, runtime, batch, fingerprint, err)
		}
	}
	providerState, err = service.profile.ProviderState(ctx)
	if err != nil {
		return ProviderWriteStatus{}, mapAppError(err, service.Revision())
	}
	if err = validateRefreshIdentity(runtime, providerState.Binding, identity); err != nil {
		return service.parkProviderWriteFailure(ctx, runtime, batch, fingerprint, err)
	}
	runtime.setFingerprint(fingerprint, false)
	baselineSnapshot, err := service.profile.Load(ctx)
	if err != nil {
		return service.writeStatus(ctx, mapAppError(err, service.Revision()))
	}
	replayed, err := profilereplay.Replay(baselineSnapshot)
	if err != nil {
		return service.writeStatus(ctx, mapAppError(err, service.Revision()))
	}
	baseline := providerWriteResponseBaseline{
		transactions:    transactionRecordIndex(baselineSnapshot.Committed.Transactions),
		identities:      providerWriteIdentityIndexes(runtime.provider, baselineSnapshot.Committed.ExternalIdentities),
		activeMerchants: make(map[domain.EntityID]bool, len(replayed.Effective.Merchants)),
	}
	for _, merchant := range replayed.Effective.Merchants {
		baseline.activeMerchants[merchant.ID] = !merchant.Retired
	}

	for batch.Phase == store.WritePhaseWriting {
		if runtime.providerWritePausePending() {
			return service.writeStatus(ctx, nil)
		}
		now := runtime.now().UTC().Truncate(time.Millisecond)
		renewed, renewErr := service.profile.RenewProviderOperationLease(
			ctx, runtime.instanceID, store.ProviderOperationWrite,
			now.Add(runtime.leaseDuration), now,
		)
		if renewErr != nil || !renewed {
			if renewErr == nil {
				renewErr = provider.NewError(provider.CodeWriteStale)
			}
			return service.writeStatus(ctx, renewErr)
		}
		items, claimStarted, claimErr := runtime.claimProviderWriteItemsUnlessPaused(func() (
			[]store.WriteItem,
			error,
		) {
			return service.profile.ClaimProviderWriteItems(ctx, store.ClaimProviderWriteRequest{
				BatchID: batch.ID, ExpectedVersion: batch.Version,
				LeaseOwnerID: runtime.instanceID, LeaseKind: store.ProviderOperationWrite,
				ObservedAt: now, Limit: providerWriteConcurrency,
			})
		})
		if !claimStarted {
			return service.writeStatus(ctx, nil)
		}
		if claimErr != nil {
			return service.writeStatus(ctx, mapAppError(claimErr, service.Revision()))
		}
		if len(items) == 0 {
			return service.writeStatus(ctx, provider.NewError(provider.CodeWriteStale))
		}
		outcomes, workerPanic, callErr := service.runProviderWriteCallsWithHeartbeat(ctx, runtime, writer, items)
		if workerPanic != nil {
			// Save received results and park uncertain writes before notifying the host.
			// A storage failure must not prevent the original panic from reaching it.
			defer func() { panic(workerPanic) }()
		}
		slices.SortFunc(outcomes, func(left, right providerWriteOutcome) int {
			return left.item.Position - right.item.Position
		})
		if auditErr := service.auditProviderWriteOutcomes(ctx, outcomes, runtime.now().UTC()); auditErr != nil {
			return service.writeStatus(ctx, mapAppError(auditErr, service.Revision()))
		}
		var firstFailure *providerWriteOutcome
		for _, outcome := range outcomes {
			observedAt := runtime.now().UTC()
			if outcome.err != nil {
				firstFailure = preferredProviderWriteFailure(firstFailure, outcome)
				continue
			}
			currentState, stateErr := service.profile.ProviderWriteState(ctx)
			if stateErr != nil || currentState.Batch == nil {
				if stateErr == nil {
					stateErr = provider.NewError(provider.CodeWriteStale)
				}
				return service.writeStatus(ctx, stateErr)
			}
			batch = *currentState.Batch
			normalized, normalizeErr := normalizeProviderWriteResult(
				outcome.item, outcome.updateResult, outcome.deleteResult, currentState, baseline, observedAt,
			)
			if normalizeErr != nil {
				failed := outcome
				failed.err = normalizeErr
				if auditErr := service.auditProviderWriteOutcomes(ctx, []providerWriteOutcome{failed}, observedAt); auditErr != nil {
					return service.writeStatus(ctx, mapAppError(auditErr, service.Revision()))
				}
				firstFailure = preferredProviderWriteFailure(firstFailure, failed)
				continue
			}
			batch, err = service.profile.RecordProviderWriteResult(
				ctx, store.RecordProviderWriteResultRequest{
					BatchID: batch.ID, ExpectedVersion: batch.Version,
					LeaseOwnerID: runtime.instanceID, LeaseKind: store.ProviderOperationWrite,
					ItemID: outcome.item.ID, Result: normalized, ObservedAt: now,
				},
			)
			if err != nil {
				return service.writeStatus(ctx, mapAppError(err, service.Revision()))
			}
		}
		if callErr != nil && batch.Phase != store.WritePhaseReconciling {
			failed := providerWriteOutcome{
				item: items[0], err: provider.NewWriteFailure(provider.WriteOutcomeUnknown),
			}
			firstFailure = preferredProviderWriteFailure(firstFailure, failed)
			batch, err = service.ensureProviderWriteLeaseAfterHeartbeat(ctx, runtime, batch)
			if err != nil {
				return service.writeStatus(ctx, err)
			}
		}
		if workerPanic != nil && batch.Phase != store.WritePhaseReconciling {
			return service.parkProviderWriteFailure(
				ctx, runtime, batch, fingerprint, provider.NewWriteFailure(provider.WriteOutcomeUnknown),
			)
		}
		if firstFailure != nil {
			if providerWriteUnavailableCanRetry(firstFailure.item, firstFailure.err) {
				delay := min(
					60*time.Second,
					2*time.Second*time.Duration(1<<min(firstFailure.item.AttemptCount-1, 5)),
				)
				if err = runtime.sleep(ctx, delay); err != nil {
					return service.writeStatus(ctx, err)
				}
				continue
			}
			return service.handleProviderWriteItemError(
				ctx, runtime, batch, fingerprint, firstFailure.err,
			)
		}
		if batch.Phase == store.WritePhaseReconciling {
			if callErr != nil {
				batch, err = service.ensureProviderWriteLeaseAfterHeartbeat(ctx, runtime, batch)
				if err != nil {
					return service.writeStatus(ctx, err)
				}
			}
			return service.finalizeProviderWrite(ctx, runtime, batch)
		}
	}
	return service.writeStatus(ctx, nil)
}

func (runtime *providerRuntimeState) beginProviderWriteRun() bool {
	runtime.writeControlMu.Lock()
	defer runtime.writeControlMu.Unlock()
	if runtime.writePauseRequested || runtime.writeRuns > 0 {
		return false
	}
	if runtime.writeRuns == 0 {
		runtime.writeIdle = make(chan struct{})
	}
	runtime.writeRuns++
	return true
}

func (runtime *providerRuntimeState) claimProviderWriteItemsUnlessPaused(
	claim func() ([]store.WriteItem, error),
) ([]store.WriteItem, bool, error) {
	runtime.writeControlMu.Lock()
	defer runtime.writeControlMu.Unlock()
	if runtime.writePauseRequested {
		return nil, false, nil
	}
	items, err := claim()
	return items, true, err
}

func (runtime *providerRuntimeState) endProviderWriteRun() {
	runtime.writeControlMu.Lock()
	defer runtime.writeControlMu.Unlock()
	runtime.writeRuns--
	if runtime.writeRuns == 0 && runtime.writeIdle != nil {
		close(runtime.writeIdle)
		runtime.writeIdle = nil
	}
}

func (runtime *providerRuntimeState) requestProviderWritePause() (<-chan struct{}, bool) {
	runtime.writeControlMu.Lock()
	defer runtime.writeControlMu.Unlock()
	runtime.writePauseRequested = true
	return runtime.writeIdle, runtime.writeRuns > 0
}

func (runtime *providerRuntimeState) clearProviderWritePause() {
	runtime.writeControlMu.Lock()
	defer runtime.writeControlMu.Unlock()
	runtime.writePauseRequested = false
}

func (runtime *providerRuntimeState) providerWritePausePending() bool {
	runtime.writeControlMu.Lock()
	defer runtime.writeControlMu.Unlock()
	return runtime.writePauseRequested
}

type providerWriteOutcome struct {
	item         store.WriteItem
	updateResult provider.TransactionUpdateResult
	deleteResult provider.TransactionDeleteResult
	err          error
	panic        *ProviderWritePanic
}

// ProviderWritePanic carries a worker panic to its owner after all workers have stopped.
type ProviderWritePanic struct {
	Value    any
	Counters []uintptr
}

func (failure *ProviderWritePanic) Error() string {
	message := fmt.Sprintf("provider write panic: %v", failure.Value)
	frames := runtime.CallersFrames(failure.Counters)
	for {
		frame, more := frames.Next()
		message += fmt.Sprintf("\n    %s (%s:%d)", frame.Function, filepath.Base(frame.File), frame.Line)
		if !more {
			return message
		}
	}
}

func captureProviderWritePanic(value any) *ProviderWritePanic {
	counters := make([]uintptr, 64)
	return &ProviderWritePanic{Value: value, Counters: counters[:runtime.Callers(1, counters)]}
}

func runProviderWriteCalls(
	ctx context.Context,
	cancel context.CancelCauseFunc,
	writer provider.Writer,
	items []store.WriteItem,
	providerKind string,
	state store.ProviderWriteState,
) []providerWriteOutcome {
	results := make(chan providerWriteOutcome, len(items))
	for _, item := range items {
		item := item.Clone()
		go func() {
			outcome := providerWriteOutcome{item: item}
			defer func() {
				if recovered := recover(); recovered != nil {
					outcome.panic = captureProviderWritePanic(recovered)
					outcome.err = provider.NewWriteFailure(provider.WriteOutcomeUnknown)
					cancel(outcome.panic)
				}
				results <- outcome
			}()
			switch item.Kind {
			case store.WriteItemUpdate:
				update, err := providerTransactionUpdate(item, providerKind, state)
				if err != nil {
					outcome.err = err
				} else {
					outcome.updateResult, outcome.err = writer.UpdateTransaction(ctx, update)
				}
			case store.WriteItemDelete:
				outcome.deleteResult, outcome.err = writer.DeleteTransaction(
					ctx, item.TransactionExternalID,
				)
			default:
				outcome.err = provider.NewWriteFailure(provider.WriteExpectationInvalid)
			}
		}()
	}
	outcomes := make([]providerWriteOutcome, 0, len(items))
	for range items {
		outcomes = append(outcomes, <-results)
	}
	return outcomes
}

func (service *Service) runProviderWriteCallsWithHeartbeat(
	ctx context.Context,
	runtime *providerRuntimeState,
	writer provider.Writer,
	items []store.WriteItem,
) ([]providerWriteOutcome, *ProviderWritePanic, error) {
	state, err := service.profile.ProviderWriteState(ctx)
	if err != nil {
		return nil, nil, err
	}
	writeContext, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	heartbeatDone := make(chan error, 1)
	stopHeartbeat := make(chan struct{})
	go func() {
		var heartbeatErr error
		defer func() {
			if recovered := recover(); recovered != nil {
				heartbeatErr = captureProviderWritePanic(recovered)
				cancel(heartbeatErr)
			}
			heartbeatDone <- heartbeatErr
		}()
		ticker := time.NewTicker(runtime.heartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopHeartbeat:
				return
			case <-writeContext.Done():
				return
			case <-ticker.C:
				observedAt := runtime.now().UTC().Truncate(time.Millisecond)
				renewed, err := service.profile.RenewProviderOperationLease(
					writeContext, runtime.instanceID, store.ProviderOperationWrite,
					observedAt.Add(runtime.leaseDuration), observedAt,
				)
				if err != nil {
					if writeContext.Err() != nil {
						return
					}
					cancel(err)
					heartbeatErr = err
					return
				}
				if !renewed {
					failure := provider.NewError(provider.CodeWriteStale)
					cancel(failure)
					heartbeatErr = failure
					return
				}
			}
		}
	}()
	outcomes := runProviderWriteCalls(writeContext, cancel, writer, items, runtime.provider, state)
	close(stopHeartbeat)
	heartbeatErr := <-heartbeatDone
	if failure, ok := heartbeatErr.(*ProviderWritePanic); ok {
		return outcomes, failure, heartbeatErr
	}
	for _, outcome := range outcomes {
		if outcome.panic != nil {
			return outcomes, outcome.panic, heartbeatErr
		}
	}
	return outcomes, nil, heartbeatErr
}

func firstAttemptedPendingUpdateItem(items []store.WriteItem) (store.WriteItem, bool) {
	for _, item := range items {
		if item.Kind == store.WriteItemUpdate &&
			item.State == store.WriteItemPending && item.AttemptCount > 0 {
			return item, true
		}
	}
	return store.WriteItem{}, false
}

func firstExhaustedPendingWriteItem(items []store.WriteItem) (store.WriteItem, bool) {
	for _, item := range items {
		if item.State == store.WriteItemPending && item.AttemptCount >= providerWriteAttempts {
			return item, true
		}
	}
	return store.WriteItem{}, false
}

func preferredProviderWriteFailure(
	current *providerWriteOutcome,
	candidate providerWriteOutcome,
) *providerWriteOutcome {
	if current == nil || providerWriteFailurePriority(candidate.err) > providerWriteFailurePriority(current.err) {
		selected := candidate
		return &selected
	}
	return current
}

func providerWriteFailurePriority(failure error) int {
	reason, ok := provider.WriteFailureReasonOf(failure)
	if ok {
		if reason == provider.WriteUnavailableExhausted || reason == provider.WriteResponseIncomplete {
			return 1
		}
		return 2
	}
	if code, found := provider.CodeOf(failure); found &&
		code != provider.CodeUnavailable && code != provider.CodeRateLimited &&
		code != provider.CodeReconnectRequired {
		return 2
	}
	return 1
}

func (service *Service) reacquireProviderWriteLease(
	ctx context.Context,
	runtime *providerRuntimeState,
	batch store.WriteBatch,
) (store.WriteBatch, error) {
	now := runtime.now().UTC().Truncate(time.Millisecond)
	resumed, err := service.profile.ResumeProviderWrite(ctx, store.ResumeProviderWriteRequest{
		BatchID: batch.ID, ExpectedVersion: batch.Version,
		Lease: store.ProviderOperationLease{
			OwnerID: runtime.instanceID, Renderer: runtime.renderer,
			Kind: store.ProviderOperationWrite, ExpiresAt: now.Add(runtime.leaseDuration),
		},
		ObservedAt: now,
	})
	if err != nil {
		return store.WriteBatch{}, mapAppError(err, service.Revision())
	}
	return resumed, nil
}

func (service *Service) ensureProviderWriteLeaseAfterHeartbeat(
	ctx context.Context,
	runtime *providerRuntimeState,
	batch store.WriteBatch,
) (store.WriteBatch, error) {
	state, err := service.profile.ProviderState(ctx)
	if err != nil {
		return store.WriteBatch{}, mapAppError(err, service.Revision())
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	if state.Write != nil && state.Write.ID == batch.ID && state.Lease != nil &&
		state.Lease.OwnerID == runtime.instanceID &&
		state.Lease.Kind == store.ProviderOperationWrite && state.Lease.ExpiresAt.After(now) {
		return state.Write.Clone(), nil
	}
	return service.reacquireProviderWriteLease(ctx, runtime, batch)
}

func providerTransactionUpdate(item store.WriteItem, providerKind string, state store.ProviderWriteState) (provider.TransactionUpdate, error) {
	update := provider.TransactionUpdate{TransactionExternalID: item.TransactionExternalID, ClearCategory: item.ClearCategory}
	if item.RequestedMerchantName != nil {
		if providerKind == "ynab" && (item.Expectation != store.WriteExpectationNew || !item.GroupLeader) {
			id := item.ExpectedMerchantExternalID
			if item.Expectation == store.WriteExpectationNew {
				id = providerWriteGroupResultID(state, item.NewGroupKey)
			}
			if id == "" {
				return provider.TransactionUpdate{}, provider.NewWriteFailure(provider.WriteExpectationInvalid)
			}
			update.MerchantExternalID = provider.Some(id)
		} else {
			update.MerchantName = provider.Some(*item.RequestedMerchantName)
		}
	}
	if item.RequestedCategoryExternalID != nil {
		update.CategoryExternalID = provider.Some(*item.RequestedCategoryExternalID)
	}
	if item.RequestedHidden != nil {
		update.Hidden = provider.Some(*item.RequestedHidden)
	}
	return update, nil
}

type providerWriteResponseBaseline struct {
	transactions    map[domain.EntityID]domain.TransactionRecord
	identities      providerWriteIdentities
	activeMerchants map[domain.EntityID]bool
}

func normalizeProviderWriteResult(
	item store.WriteItem,
	updateResponse provider.TransactionUpdateResult,
	deleteResponse provider.TransactionDeleteResult,
	state store.ProviderWriteState,
	baseline providerWriteResponseBaseline,
	recordedAt time.Time,
) (store.WriteResult, error) {
	if item.Kind == store.WriteItemDelete {
		if deleteResponse.TransactionExternalID != item.TransactionExternalID {
			return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
		}
		return store.WriteResult{
			Kind: store.WriteItemDelete, ItemID: item.ID,
			TransactionExternalID: deleteResponse.TransactionExternalID,
			AlreadyAbsent:         deleteResponse.AlreadyAbsent, RecordedAt: recordedAt,
		}, nil
	}
	if item.Kind != store.WriteItemUpdate {
		return store.WriteResult{}, provider.NewWriteFailure(provider.WriteExpectationInvalid)
	}
	response := updateResponse
	if response.CategoryCleared && response.CategoryExternalID.Present {
		return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
	}
	if response.TransactionExternalID != item.TransactionExternalID {
		return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
	}
	result := store.WriteResult{
		Kind:   item.Kind,
		ItemID: item.ID, TransactionExternalID: response.TransactionExternalID,
		RecordedAt:      recordedAt,
		CategoryCleared: response.CategoryCleared,
	}
	if response.MerchantExternalID.Present {
		value := response.MerchantExternalID.Value
		if value == "" {
			return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
		}
		result.MerchantExternalID = &value
	}
	if response.MerchantLabel.Present {
		value := response.MerchantLabel.Value
		if value != "" {
			result.MerchantLabel = &value
		}
	}
	if response.CategoryExternalID.Present {
		value := response.CategoryExternalID.Value
		if value != "" {
			result.CategoryExternalID = &value
		}
	}
	if response.Hidden.Present {
		value := response.Hidden.Value
		result.Hidden = &value
	}
	if item.RequestedMerchantName != nil {
		if result.MerchantExternalID == nil {
			return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
		}
		switch item.Expectation {
		case store.WriteExpectationExisting, store.WriteExpectationMergeDestination:
			if *result.MerchantExternalID != item.ExpectedMerchantExternalID {
				result.OverrideCount++
			}
		case store.WriteExpectationNew:
			// A new-name response changes identity ownership. Reject collisions before
			// recording success or releasing followers, not later during finalization.
			owner := baseline.identities.local(domain.EntityKindMerchant, *result.MerchantExternalID)
			if owner != item.RequestedMerchantLocalID && baseline.activeMerchants[owner] {
				return store.WriteResult{}, provider.NewWriteFailure(provider.WriteIdentityConflict)
			}
			// Earlier results may have claimed an identity absent from the baseline,
			// including a leader from another group in this same concurrent request set.
			claimed := make(map[string]bool)
			for _, prior := range state.Results {
				if prior.MerchantExternalID != nil && *prior.MerchantExternalID == *result.MerchantExternalID {
					claimed[prior.ItemID] = true
				}
			}
			for _, prior := range state.Items {
				if claimed[prior.ID] && prior.RequestedMerchantLocalID != "" && prior.RequestedMerchantLocalID != item.RequestedMerchantLocalID {
					return store.WriteResult{}, provider.NewWriteFailure(provider.WriteIdentityConflict)
				}
			}
			expected := providerWriteGroupResultID(state, item.NewGroupKey)
			if !item.GroupLeader && expected == "" {
				return store.WriteResult{}, provider.NewWriteFailure(provider.WriteExpectationInvalid)
			}
			if expected != "" && expected != *result.MerchantExternalID {
				return store.WriteResult{}, provider.NewWriteFailure(provider.WriteIdentityConflict)
			}
		default:
			return store.WriteResult{}, provider.NewWriteFailure(provider.WriteExpectationInvalid)
		}
	}
	if item.RequestedCategoryExternalID != nil {
		if result.CategoryExternalID == nil && !result.CategoryCleared {
			return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
		}
		if result.CategoryCleared || *result.CategoryExternalID != *item.RequestedCategoryExternalID {
			result.OverrideCount++
		}
	}
	if item.ClearCategory {
		if result.CategoryExternalID == nil && !result.CategoryCleared {
			return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
		}
		if !result.CategoryCleared {
			result.OverrideCount++
		}
	}
	if baseline.identities.providerKind == "ynab" {
		before := baseline.transactions[item.TransactionID]
		if item.RequestedMerchantName == nil && result.MerchantExternalID != nil &&
			baseline.identities.external(domain.EntityKindMerchant, before.MerchantID) != *result.MerchantExternalID {
			result.OverrideCount++
		}
		if item.RequestedCategoryExternalID == nil && !item.ClearCategory {
			if (result.CategoryCleared && before.CategoryID != domain.UncategorizedCategoryID) ||
				(result.CategoryExternalID != nil && baseline.identities.external(domain.EntityKindCategory, before.CategoryID) != *result.CategoryExternalID) {
				result.OverrideCount++
			}
		}
	}
	if item.RequestedHidden != nil {
		if result.Hidden == nil {
			return store.WriteResult{}, provider.NewWriteFailure(provider.WriteResponseIncomplete)
		}
		if *result.Hidden != *item.RequestedHidden {
			result.OverrideCount++
		}
	}
	return result, nil
}

func providerWriteGroupResultID(state store.ProviderWriteState, groupKey string) string {
	itemByID := make(map[string]store.WriteItem, len(state.Items))
	for _, item := range state.Items {
		itemByID[item.ID] = item
	}
	for _, result := range state.Results {
		item := itemByID[result.ItemID]
		if item.NewGroupKey == groupKey && result.MerchantExternalID != nil {
			return *result.MerchantExternalID
		}
	}
	return ""
}

func (service *Service) reloadProviderWriter(
	ctx context.Context,
	runtime *providerRuntimeState,
	fingerprint provider.SessionFingerprint,
	failure error,
) (provider.Writer, provider.SessionFingerprint, provider.ProfileIdentity, error) {
	code, ok := provider.CodeOf(failure)
	if !ok || code != provider.CodeReconnectRequired {
		return nil, fingerprint, provider.ProfileIdentity{}, normalizeProviderError(failure)
	}
	if runtime.writeSource == nil {
		return nil, fingerprint, provider.ProfileIdentity{},
			provider.NewError(provider.CodeWriteUnsupported)
	}
	writer, replacement, err := runtime.writeSource.Writer(ctx, true)
	if err != nil {
		return nil, replacement, provider.ProfileIdentity{}, normalizeProviderError(err)
	}
	identity, err := writer.ProbeIdentity(ctx)
	if err != nil {
		return nil, replacement, provider.ProfileIdentity{}, normalizeProviderError(err)
	}
	return writer, replacement, identity, nil
}

func (service *Service) handleProviderWriteItemError(
	ctx context.Context,
	runtime *providerRuntimeState,
	batch store.WriteBatch,
	fingerprint provider.SessionFingerprint,
	failure error,
) (ProviderWriteStatus, error) {
	code, ok := provider.CodeOf(failure)
	if !ok {
		failure = provider.NewWriteFailure(provider.WriteResponseIncomplete)
		code = provider.CodeWriteAttentionRequired
	}
	if code == provider.CodeUnavailable {
		failure = provider.NewWriteFailure(provider.WriteUnavailableExhausted)
	}
	return service.parkProviderWriteFailure(ctx, runtime, batch, fingerprint, failure)
}

func providerWriteUnavailableCanRetry(item store.WriteItem, failure error) bool {
	if item.AttemptCount >= providerWriteAttempts {
		return false
	}
	code, ok := provider.CodeOf(failure)
	if ok && code == provider.CodeUnavailable {
		return true
	}
	reason, hasReason := provider.WriteFailureReasonOf(failure)
	return item.Kind == store.WriteItemDelete && hasReason && reason == provider.WriteOutcomeUnknown
}

func (service *Service) parkProviderWriteFailure(
	ctx context.Context,
	runtime *providerRuntimeState,
	batch store.WriteBatch,
	fingerprint provider.SessionFingerprint,
	failure error,
) (ProviderWriteStatus, error) {
	code, ok := provider.CodeOf(failure)
	if !ok {
		code = provider.CodeDataInvalid
	}
	phase := store.WritePhaseAttentionRequired
	class := store.WriteAttentionReconcileOnly
	reason := store.WriteAttentionResponseIncomplete
	nextEligible := time.Time{}
	if writeReason, found := provider.WriteFailureReasonOf(failure); found {
		reason = store.WriteAttentionReason(writeReason)
		if writeReason == provider.WriteUnavailableExhausted ||
			writeReason == provider.WriteResponseIncomplete {
			class = store.WriteAttentionRetryable
		}
	}
	switch code {
	case provider.CodeReconnectRequired:
		phase = store.WritePhaseReconnectRequired
		class, reason = "", ""
		runtime.setFingerprint(fingerprint, true)
	case provider.CodeRateLimited:
		phase = store.WritePhaseRateLimited
		class, reason = "", ""
		retryAfter, hasRetry := provider.RetryAfterOf(failure)
		if !hasRetry {
			retryAfter = time.Minute
		}
		nextEligible = runtime.now().UTC().Truncate(time.Millisecond).Add(retryAfter)
	case provider.CodeIdentityMismatch:
		reason = store.WriteAttentionRetiredIdentity
	case provider.CodeMoneyMismatch:
		reason = store.WriteAttentionExpectationInvalid
	case provider.CodeWriteAttentionRequired:
	default:
		reason = store.WriteAttentionResponseIncomplete
		class = store.WriteAttentionRetryable
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	_, err := service.profile.ParkProviderWrite(ctx, store.ParkProviderWriteRequest{
		BatchID: batch.ID, ExpectedVersion: batch.Version,
		LeaseOwnerID: runtime.instanceID, LeaseKind: store.ProviderOperationWrite,
		Phase: phase, AttentionClass: class, AttentionReason: reason,
		NextEligible: nextEligible, ObservedAt: now,
	})
	if err != nil {
		return service.writeStatus(ctx, mapAppError(err, service.Revision()))
	}
	return service.writeStatus(ctx, failure)
}

func providerErrorForWritePhase(phase store.WriteBatchPhase) error {
	switch phase {
	case store.WritePhasePaused:
		return provider.NewError(provider.CodeWritePaused)
	case store.WritePhaseRateLimited:
		return provider.NewError(provider.CodeWriteNotEligible)
	case store.WritePhaseReconnectRequired:
		return provider.NewError(provider.CodeReconnectRequired)
	case store.WritePhaseAttentionRequired:
		return provider.NewError(provider.CodeWriteAttentionRequired)
	case store.WritePhaseReconcileConfirmationRequired:
		return provider.NewError(provider.CodeDeletionConfirmationRequired)
	default:
		return provider.NewError(provider.CodeWriteStale)
	}
}

func (service *Service) writeStatus(
	ctx context.Context,
	failure error,
) (ProviderWriteStatus, error) {
	state, err := service.profile.ProviderState(ctx)
	if err != nil {
		return ProviderWriteStatus{}, mapAppError(err, service.Revision())
	}
	return service.writeStatusOf(ctx, state, failure)
}

func (service *Service) writeStatusOf(
	ctx context.Context,
	state store.ProviderState,
	failure error,
) (ProviderWriteStatus, error) {
	status := providerWriteStatusFromState(state)
	var err error
	if runtime, runtimeErr := service.requireProviderRuntime(); runtimeErr == nil {
		clearExpiredProviderWriteOwner(&status, state, runtime.now().UTC().Truncate(time.Millisecond))
		status.CanCheckOutcome, err = service.canCheckProviderWriteOutcome(ctx, runtime, status)
		if err != nil {
			return status, mapAppError(err, service.Revision())
		}
	}
	if failure != nil {
		return status, providerWriteAppError(failure, service.Revision())
	}
	return status, nil
}

func providerWriteAppError(err error, revision uint64) error {
	if _, ok := provider.CodeOf(err); ok {
		return newAppError(AppErrorCode(mustProviderCode(err)), revision, err)
	}
	return mapAppError(err, revision)
}

func mustProviderCode(err error) provider.ErrorCode {
	code, _ := provider.CodeOf(err)
	return code
}

func sleepProviderContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (service *Service) finalizeProviderWrite(
	ctx context.Context,
	runtime *providerRuntimeState,
	batch store.WriteBatch,
) (ProviderWriteStatus, error) {
	// Publish the cleared batch and its completion warning together to readers.
	service.interactions.Lock()
	defer service.interactions.Unlock()
	now := runtime.now().UTC().Truncate(time.Millisecond)
	commit, err := service.profile.FinalizeProviderWrite(ctx, store.FinalizeProviderWriteRequest{
		BatchID: batch.ID, ExpectedVersion: batch.Version,
		ExpectedRevision: batch.PreparedRevision, ExpectedGeneration: batch.RefreshGeneration,
		LeaseOwnerID: runtime.instanceID, LeaseKind: store.ProviderOperationWrite,
		ObservedAt: now,
	}, BuildProviderWriteFinalization)
	if err = service.reloadAfterAuditedCommit(ctx, commit.Revision, err); err != nil {
		return service.writeStatus(ctx, mapAppError(err, service.Revision()))
	}
	status := completedProviderWriteStatus(commit.Summary, batch.RefreshGeneration)
	status.AuditWarning = service.completionAuditWarning()
	return status, nil
}

// PauseProviderWrite prevents future claims while preserving all durable item facts.
func (service *Service) PauseProviderWrite(
	ctx context.Context,
	expectedVersion uint64,
) (ProviderWriteStatus, error) {
	runtime, err := service.requireProviderRuntime()
	if err != nil {
		return ProviderWriteStatus{}, err
	}
	state, err := service.profile.ProviderWriteState(ctx)
	if err != nil || state.Batch == nil {
		return service.writeStatus(ctx, err)
	}
	if state.Batch.Version != expectedVersion {
		return service.writeStatus(ctx, provider.NewError(provider.CodeWriteStale))
	}
	idle, running := runtime.requestProviderWritePause()
	defer runtime.clearProviderWritePause()
	if running {
		select {
		case <-ctx.Done():
			return service.writeStatus(ctx, ctx.Err())
		case <-idle:
		}
	}
	state, err = service.profile.ProviderWriteState(ctx)
	if err != nil || state.Batch == nil {
		return service.writeStatus(ctx, err)
	}
	if state.Batch.Phase != store.WritePhaseWriting {
		return service.writeStatus(ctx, nil)
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	batch, err := service.profile.ParkProviderWrite(ctx, store.ParkProviderWriteRequest{
		BatchID: state.Batch.ID, ExpectedVersion: state.Batch.Version,
		LeaseOwnerID: runtime.instanceID, LeaseKind: store.ProviderOperationWrite,
		Phase: store.WritePhasePaused, ObservedAt: now,
	})
	if err != nil {
		return service.writeStatus(ctx, mapAppError(err, service.Revision()))
	}
	return providerWriteStatusFromState(store.ProviderState{Write: &batch}), nil
}

// ResumeProviderWrite reacquires ownership and advances paused or retryable work.
func (service *Service) ResumeProviderWrite(
	ctx context.Context,
	expectedVersion uint64,
) (ProviderWriteStatus, error) {
	status, execution, err := service.ReserveProviderWriteExecution(ctx, expectedVersion)
	if err != nil || execution == nil {
		return status, err
	}
	return execution.Run(ctx)
}

func providerWritePhaseAllowsAttemptedRetry(batch store.WriteBatch) bool {
	if batch.Phase == store.WritePhaseReconnectRequired || batch.Phase == store.WritePhaseRateLimited {
		return true
	}
	return batch.Phase == store.WritePhaseAttentionRequired &&
		batch.AttentionClass == store.WriteAttentionRetryable &&
		batch.AttentionReason == store.WriteAttentionUnavailableExhausted
}

// StopAndReconcileProviderWrite abandons the frozen intent and fetches provider truth.
func (service *Service) StopAndReconcileProviderWrite(
	ctx context.Context,
	request ProviderWriteReconcileRequest,
) (ProviderWriteResult, error) {
	if request.ProjectionOnly {
		return service.projectProviderWriteReconcile(ctx, request)
	}
	return service.stopAndReconcileProviderWrite(ctx, request)
}

func (service *Service) stopAndReconcileProviderWrite(
	ctx context.Context,
	request ProviderWriteReconcileRequest,
) (ProviderWriteResult, error) {
	if request.ExpectedRevision != 0 {
		if _, refreshErr := service.Refresh(ctx); refreshErr != nil {
			return ProviderWriteResult{}, refreshErr
		}
		if request.ExpectedRevision != service.Revision() {
			return ProviderWriteResult{}, newAppError(
				AppRevisionConflict, service.Revision(), errors.New("reconcile revision is stale"),
			)
		}
	}
	runtime, err := service.requireProviderRuntime()
	if err != nil {
		return ProviderWriteResult{}, err
	}
	state, err := service.profile.ProviderWriteState(ctx)
	if err != nil || state.Batch == nil || state.Batch.Version != request.ExpectedVersion {
		return ProviderWriteResult{}, providerWriteAppError(
			provider.NewError(provider.CodeWriteStale), service.Revision(),
		)
	}
	if state.Batch.Phase != store.WritePhaseAttentionRequired &&
		state.Batch.Phase != store.WritePhasePaused &&
		state.Batch.Phase != store.WritePhaseReconnectRequired &&
		state.Batch.Phase != store.WritePhaseReconcileConfirmationRequired &&
		(state.Batch.Phase != store.WritePhaseReconciling ||
			state.Batch.ResumeTarget != store.WriteResumeReconciling) {
		return ProviderWriteResult{}, providerWriteAppError(
			provider.NewError(provider.CodeWriteAttentionRequired), service.Revision(),
		)
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	batch, err := service.profile.ResumeProviderWrite(ctx, store.ResumeProviderWriteRequest{
		BatchID: state.Batch.ID, ExpectedVersion: request.ExpectedVersion,
		Lease: store.ProviderOperationLease{
			OwnerID: runtime.instanceID, Renderer: runtime.renderer,
			Kind: store.ProviderOperationReconcile, ExpiresAt: now.Add(runtime.leaseDuration),
		},
		ObservedAt: now,
	})
	if err != nil {
		return ProviderWriteResult{}, mapAppError(err, service.Revision())
	}
	defer service.releaseLeaseOnPanic(ctx, runtime.instanceID, store.ProviderOperationReconcile)
	providerState, err := service.profile.ProviderState(ctx)
	if err != nil {
		return ProviderWriteResult{}, mapAppError(err, service.Revision())
	}
	candidate, identity, fingerprint, err := service.fetchProviderCandidateWithOperationHeartbeat(
		ctx, runtime, store.ProviderOperationReconcile, provider.CodeWriteStale,
		provider.FetchRequest{LastSuccess: providerState.Refresh.LastSuccess, Now: now},
	)
	if err != nil {
		return service.parkProviderWriteReconcile(ctx, runtime, batch, fingerprint, err)
	}
	if err = validateRefreshIdentity(runtime, providerState.Binding, identity); err != nil {
		return service.parkProviderWriteReconcile(ctx, runtime, batch, fingerprint, err)
	}
	existing, removed := providerRemovalCounts(service.snapshotCommitted(), candidate, runtime.provider)
	proposedIDs, proposedSuffixes, err := proposedProviderMaterial(
		runtime.provider, candidate, runtime.random,
	)
	if err != nil {
		_ = service.profile.ReleaseProviderOperationLease(
			ctx, runtime.instanceID, store.ProviderOperationReconcile,
		)
		return ProviderWriteResult{}, newAppError(AppStoreError, service.Revision(), err)
	}
	if ProviderDeletionConfirmationRequired(existing, removed) {
		expiresAt := now.Add(runtime.confirmationTTL)
		token, tokenErr := runtime.parkWriteConfirmation(providerWriteConfirmation{
			owner: runtime.instanceID, expiresAt: expiresAt,
			batchID: batch.ID, batchVersion: batch.Version + 1,
			generation:      providerState.Refresh.Generation,
			remoteProfileID: identity.RemoteID, candidate: candidate.Clone(),
			proposedIDs:      cloneProviderIDs(proposedIDs),
			proposedSuffixes: cloneProviderStrings(proposedSuffixes),
		}, runtime.random, now)
		if tokenErr != nil {
			_ = service.profile.ReleaseProviderOperationLease(
				ctx, runtime.instanceID, store.ProviderOperationReconcile,
			)
			return ProviderWriteResult{}, newAppError(AppStoreError, service.Revision(), tokenErr)
		}
		parked, parkErr := service.profile.ParkProviderWrite(ctx, store.ParkProviderWriteRequest{
			BatchID: batch.ID, ExpectedVersion: batch.Version,
			LeaseOwnerID: runtime.instanceID, LeaseKind: store.ProviderOperationReconcile,
			Phase: store.WritePhaseReconcileConfirmationRequired, ObservedAt: now,
		})
		if parkErr != nil {
			_, _ = runtime.takeWriteConfirmation(token, now)
			return ProviderWriteResult{}, mapAppError(parkErr, service.Revision())
		}
		return ProviderWriteResult{
			Revision: service.Revision(), Status: providerWriteStatusFromState(store.ProviderState{
				Write: &parked,
			}), ConfirmationToken: token, ConfirmationExpiresAt: expiresAt,
		}, providerAppError(provider.CodeDeletionConfirmationRequired, service.Revision())
	}
	return service.foldProviderWriteReconcile(
		ctx, runtime, batch, providerState, candidate, proposedIDs, proposedSuffixes, request,
	)
}

// ConfirmProviderWriteReconcile folds one still-live process-local reconcile candidate.
func (service *Service) ConfirmProviderWriteReconcile(
	ctx context.Context,
	request ProviderWriteReconcileRequest,
) (ProviderWriteResult, error) {
	if request.ExpectedRevision != 0 {
		if _, refreshErr := service.Refresh(ctx); refreshErr != nil {
			return ProviderWriteResult{}, refreshErr
		}
		if request.ExpectedRevision != service.Revision() {
			return ProviderWriteResult{}, newAppError(
				AppRevisionConflict, service.Revision(),
				errors.New("reconcile confirmation revision is stale"),
			)
		}
	}
	runtime, err := service.requireProviderRuntime()
	if err != nil {
		return ProviderWriteResult{}, err
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	confirmation, ok := runtime.takeWriteConfirmation(request.ConfirmationToken, now)
	if !ok {
		return ProviderWriteResult{}, providerAppError(
			provider.CodeConfirmationInvalid, service.Revision(),
		)
	}
	state, err := service.profile.ProviderWriteState(ctx)
	if err != nil || state.Batch == nil || state.Batch.ID != confirmation.batchID ||
		state.Batch.Version != confirmation.batchVersion {
		return ProviderWriteResult{}, providerAppError(
			provider.CodeConfirmationInvalid, service.Revision(),
		)
	}
	providerState, err := service.profile.ProviderState(ctx)
	if err != nil || providerState.Refresh.Generation != confirmation.generation ||
		providerState.Binding == nil ||
		providerState.Binding.RemoteProfileID != confirmation.remoteProfileID {
		return ProviderWriteResult{}, providerAppError(
			provider.CodeConfirmationInvalid, service.Revision(),
		)
	}
	batch, err := service.profile.ResumeProviderWrite(ctx, store.ResumeProviderWriteRequest{
		BatchID: confirmation.batchID, ExpectedVersion: confirmation.batchVersion,
		Lease: store.ProviderOperationLease{
			OwnerID: runtime.instanceID, Renderer: runtime.renderer,
			Kind: store.ProviderOperationReconcile, ExpiresAt: now.Add(runtime.leaseDuration),
		},
		ObservedAt: now,
	})
	if err != nil {
		return ProviderWriteResult{}, providerWriteAppError(
			provider.NewError(provider.CodeConfirmationInvalid), service.Revision(),
		)
	}
	defer service.releaseLeaseOnPanic(ctx, runtime.instanceID, store.ProviderOperationReconcile)
	return service.foldProviderWriteReconcile(
		ctx, runtime, batch, providerState, confirmation.candidate,
		confirmation.proposedIDs, confirmation.proposedSuffixes, request,
	)
}

func (service *Service) foldProviderWriteReconcile(
	ctx context.Context,
	runtime *providerRuntimeState,
	batch store.WriteBatch,
	providerState store.ProviderState,
	candidate domain.ImportSnapshot,
	proposedIDs map[string]domain.EntityID,
	proposedSuffixes map[string]string,
	request ProviderWriteReconcileRequest,
) (ProviderWriteResult, error) {
	service.interactions.Lock()
	defer service.interactions.Unlock()
	commit, err := service.profile.ReconcileProviderWrite(ctx, store.ReconcileProviderWriteRequest{
		BatchID: batch.ID, ExpectedVersion: batch.Version,
		ExpectedRevision:   batch.PreparedRevision,
		ExpectedGeneration: providerState.Refresh.Generation,
		LeaseOwnerID:       runtime.instanceID, Candidate: candidate,
		ProposedIDs: proposedIDs, ProposedSuffixes: proposedSuffixes,
		ObservedAt: candidate.ObservedAt,
	}, func(inputs store.RefreshInputs) (store.RefreshPlan, error) {
		plan, _, planErr := buildProviderRefreshPlan(inputs)
		return plan, planErr
	})
	if err = service.reloadAfterAuditedCommit(ctx, commit.Revision, err); err != nil {
		return ProviderWriteResult{}, mapAppError(err, service.Revision())
	}
	mutation, err := service.reconciledView(request)
	if err != nil {
		return ProviderWriteResult{}, err
	}
	return ProviderWriteResult{
		Revision: commit.Revision, Generation: commit.Generation,
		Status:    ProviderWriteStatus{Generation: commit.Generation, AuditWarning: service.completionAuditWarning()},
		Selection: mutation.Selection, SelectionDisposition: mutation.SelectionDisposition,
		Projection: mutation.Projection,
	}, nil
}

// projectProviderWriteReconcile answers a projection-only reconcile with the request's view of
// local data. It reads nothing from the provider and leaves the batch as it is.
func (service *Service) projectProviderWriteReconcile(
	ctx context.Context,
	request ProviderWriteReconcileRequest,
) (ProviderWriteResult, error) {
	service.interactions.Lock()
	defer service.interactions.Unlock()
	if _, err := service.refreshLocked(ctx); err != nil {
		return ProviderWriteResult{}, err
	}
	mutation, err := service.reconciledView(request)
	if err != nil {
		return ProviderWriteResult{}, err
	}
	return ProviderWriteResult{
		Revision: mutation.Revision, Selection: mutation.Selection,
		SelectionDisposition: mutation.SelectionDisposition, Projection: mutation.Projection,
	}, nil
}

// reconciledView projects the request's view after a reconcile and keeps its selection. Call it
// while holding interactions.
func (service *Service) reconciledView(
	request ProviderWriteReconcileRequest,
) (MutationResult, error) {
	state := request.State
	if state.Validate() != nil {
		state = DefaultViewState()
	}
	selection := request.Selection
	if selection == "" {
		selection = EmptySelection()
	}
	return service.mutationResult(state, selection, SelectionPreserved, request.Window)
}

func (service *Service) parkProviderWriteReconcile(
	ctx context.Context,
	runtime *providerRuntimeState,
	batch store.WriteBatch,
	fingerprint provider.SessionFingerprint,
	failure error,
) (ProviderWriteResult, error) {
	code, ok := provider.CodeOf(failure)
	phase := store.WritePhaseAttentionRequired
	class := store.WriteAttentionReconcileOnly
	reason := store.WriteAttentionResponseIncomplete
	if ok && code == provider.CodeReconnectRequired {
		phase, class, reason = store.WritePhaseReconnectRequired, "", ""
		runtime.setFingerprint(fingerprint, true)
	}
	now := runtime.now().UTC().Truncate(time.Millisecond)
	parked, err := service.profile.ParkProviderWrite(ctx, store.ParkProviderWriteRequest{
		BatchID: batch.ID, ExpectedVersion: batch.Version,
		LeaseOwnerID: runtime.instanceID, LeaseKind: store.ProviderOperationReconcile,
		Phase: phase, AttentionClass: class, AttentionReason: reason, ObservedAt: now,
	})
	if err != nil {
		return ProviderWriteResult{}, mapAppError(err, service.Revision())
	}
	return ProviderWriteResult{
		Revision: service.Revision(), Status: providerWriteStatusFromState(store.ProviderState{
			Write: &parked,
		}),
	}, providerWriteAppError(failure, service.Revision())
}

func (runtime *providerRuntimeState) parkWriteConfirmation(
	confirmation providerWriteConfirmation,
	random io.Reader,
	now time.Time,
) (string, error) {
	material := make([]byte, 24)
	if _, err := io.ReadFull(random, material); err != nil {
		return "", err
	}
	token := fmt.Sprintf("%x", material)
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	for candidate, parked := range runtime.writeConfirmations {
		if !parked.expiresAt.After(now) {
			delete(runtime.writeConfirmations, candidate)
		}
	}
	runtime.writeConfirmations[token] = confirmation
	return token, nil
}

func (runtime *providerRuntimeState) takeWriteConfirmation(
	token string,
	now time.Time,
) (providerWriteConfirmation, bool) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	confirmation, ok := runtime.writeConfirmations[token]
	delete(runtime.writeConfirmations, token)
	if !ok || token == "" || confirmation.owner != runtime.instanceID ||
		!confirmation.expiresAt.After(now) {
		return providerWriteConfirmation{}, false
	}
	return confirmation, true
}

// BuildProviderWriteFinalization produces the response-adjusted commit oracle.
func BuildProviderWriteFinalization(
	inputs store.FinalizeProviderWriteInputs,
) (store.FinalizeProviderWritePlan, error) {
	if inputs.ProviderState.Binding == nil {
		return store.FinalizeProviderWritePlan{}, errors.New("finalize provider write: provider binding is missing")
	}
	providerKind := inputs.ProviderState.Binding.Kind
	if inputs.WriteState.Batch == nil ||
		inputs.WriteState.Batch.CompletedItems != inputs.WriteState.Batch.TotalItems ||
		len(inputs.WriteState.Items) != len(inputs.WriteState.Results) {
		return store.FinalizeProviderWritePlan{}, errors.New("finalize provider write: batch is incomplete")
	}
	replayed, err := Replay(inputs.Snapshot)
	if err != nil {
		return store.FinalizeProviderWritePlan{}, err
	}
	effective := replayed.Effective.Clone()
	results := make(map[string]store.WriteResult, len(inputs.WriteState.Results))
	for _, result := range inputs.WriteState.Results {
		results[result.ItemID] = result
	}
	allocations := append([]store.LabelAllocation(nil), inputs.ProviderState.Allocations...)
	lineage := append([]store.ProviderIdentityLineage(nil), inputs.ProviderState.Lineage...)
	transactionPositions := make(map[domain.EntityID]int, len(effective.Transactions))
	for index := range effective.Transactions {
		transactionPositions[effective.Transactions[index].ID] = index
	}
	for _, item := range inputs.WriteState.Items {
		result, ok := results[item.ID]
		if !ok {
			return store.FinalizeProviderWritePlan{}, errors.New("finalize provider write: result is missing")
		}
		if result.Kind != item.Kind ||
			result.TransactionExternalID != item.TransactionExternalID {
			return store.FinalizeProviderWritePlan{}, errors.New("finalize provider write: result differs from item")
		}
		index, exists := transactionPositions[item.TransactionID]
		if item.Kind == store.WriteItemDelete {
			if exists {
				return store.FinalizeProviderWritePlan{}, errors.New(
					"finalize provider write: deleted transaction remains",
				)
			}
			continue
		}
		if !exists {
			return store.FinalizeProviderWritePlan{}, errors.New("finalize provider write: transaction is missing")
		}
		if (item.RequestedMerchantName != nil || providerKind == "ynab") && result.MerchantExternalID != nil {
			if item.Expectation == store.WriteExpectationNew {
				effective.ExternalIdentities, allocations, lineage, err = rotateProviderMerchantIdentity(
					effective, effective.ExternalIdentities, allocations, lineage,
					providerKind,
					item.RequestedMerchantLocalID, *result.MerchantExternalID,
					stringValue(result.MerchantLabel, *item.RequestedMerchantName),
					inputs.WriteState.Batch.Version,
				)
				if err != nil {
					return store.FinalizeProviderWritePlan{}, err
				}
				effective.Transactions[index].MerchantID = item.RequestedMerchantLocalID
			} else if localID := activeMerchantForExternal(effective, providerKind, *result.MerchantExternalID); localID != "" {
				effective.Transactions[index].MerchantID = localID
			}
		}
		if (item.RequestedCategoryExternalID != nil || item.ClearCategory || providerKind == "ynab") && result.CategoryExternalID != nil {
			if localID := activeEntityForExternal(
				effective, providerKind, domain.EntityKindCategory, *result.CategoryExternalID,
			); localID != "" {
				effective.Transactions[index].CategoryID = localID
			}
		}
		if providerKind == "ynab" && result.CategoryCleared {
			effective.Transactions[index].CategoryID = domain.UncategorizedCategoryID
		}
		if item.RequestedHidden != nil && result.Hidden != nil {
			effective.Transactions[index].Hidden = *result.Hidden
		}
	}
	if err = effective.Validate(); err != nil {
		return store.FinalizeProviderWritePlan{}, fmt.Errorf("finalize provider write: %w", err)
	}
	known, err := profilereplay.KnownDrillsForFold(
		inputs.Snapshot.KnownDrills, effective,
		inputs.Snapshot.Journal[:inputs.Snapshot.Cursor],
	)
	if err != nil {
		return store.FinalizeProviderWritePlan{}, err
	}
	return store.FinalizeProviderWritePlan{
		Effective: effective, KnownDrills: known, Allocations: allocations, Lineage: lineage,
		Summary: store.LastWriteSummary{
			OperationCount: inputs.WriteState.Batch.FrozenOperationCount,
			ItemCount:      len(inputs.WriteState.Items),
			OverrideCount:  inputs.WriteState.Batch.OverrideCount,
		},
	}, nil
}

func activeEntityForExternal(
	profile domain.CommittedProfile,
	providerKind string,
	kind domain.EntityKind,
	externalID string,
) domain.EntityID {
	for _, identity := range profile.ExternalIdentities {
		if identity.EntityType != kind || identity.Namespace != providerNamespace(providerKind, kind) ||
			identity.ExternalID != externalID {
			continue
		}
		if kind == domain.EntityKindMerchant {
			for _, merchant := range profile.Merchants {
				if merchant.ID == identity.EntityID && !merchant.Retired {
					return identity.EntityID
				}
			}
		}
		if kind == domain.EntityKindCategory {
			for _, category := range profile.Categories {
				if category.ID == identity.EntityID && !category.Retired {
					return identity.EntityID
				}
			}
		}
	}
	return ""
}

func activeMerchantForExternal(profile domain.CommittedProfile, providerKind, externalID string) domain.EntityID {
	return activeEntityForExternal(profile, providerKind, domain.EntityKindMerchant, externalID)
}

func rotateProviderMerchantIdentity(
	profile domain.CommittedProfile,
	identities []domain.ExternalIdentity,
	allocations []store.LabelAllocation,
	lineage []store.ProviderIdentityLineage,
	providerKind string,
	localID domain.EntityID,
	returnedExternalID string,
	providerLabel string,
	batchVersion uint64,
) ([]domain.ExternalIdentity, []store.LabelAllocation, []store.ProviderIdentityLineage, error) {
	if returnedExternalID == "" || localID == "" {
		return nil, nil, nil, errors.New("rotate provider merchant identity: identity is empty")
	}
	if owner := activeMerchantForExternal(profile, providerKind, returnedExternalID); owner != "" && owner != localID {
		return nil, nil, nil, errors.New("rotate provider merchant identity: returned identity is active elsewhere")
	}
	namespace := providerNamespace(providerKind, domain.EntityKindMerchant)
	next := make([]domain.ExternalIdentity, 0, len(identities)+1)
	foundReturned := false
	for _, identity := range identities {
		if identity.EntityType == domain.EntityKindMerchant && identity.Namespace == namespace {
			if identity.ExternalID == returnedExternalID {
				foundReturned = true
				identity.EntityID = localID
			}
			if identity.EntityID == localID && identity.ExternalID != returnedExternalID {
				lineage = upsertProviderLineage(lineage, store.ProviderIdentityLineage{
					Kind: domain.EntityKindMerchant, Namespace: namespace,
					ExternalID: identity.ExternalID, PriorLocalID: localID, CurrentLocalID: localID,
					ProviderLabel: providerAllocationLabel(allocations, namespace, identity.ExternalID),
					Disposition:   "alias", BatchVersion: batchVersion,
				})
				continue
			}
		}
		next = append(next, identity)
	}
	lineage = removeProviderLineage(lineage, namespace, returnedExternalID)
	if !foundReturned {
		next = append(next, domain.ExternalIdentity{
			EntityType: domain.EntityKindMerchant, EntityID: localID,
			Namespace: namespace, ExternalID: returnedExternalID,
		})
	}
	merchant := merchantIndexByID(profile.Merchants)[localID]
	collision, err := domain.CollisionKey(providerLabel)
	if err != nil {
		return nil, nil, nil, err
	}
	allocations = upsertProviderAllocation(allocations, store.LabelAllocation{
		Kind: domain.EntityKindMerchant, Namespace: namespace, ExternalID: returnedExternalID,
		BaseCollisionKey: collision, DisplayLabel: merchant.Label,
		ProviderLabel: providerLabel, Unsuffixed: merchant.Label == providerLabel,
	})
	slices.SortFunc(next, compareExternalIdentity)
	return next, allocations, lineage, nil
}

func compareExternalIdentity(left, right domain.ExternalIdentity) int {
	if compared := string(left.EntityType) + "\x00" + left.Namespace + "\x00" + left.ExternalID; compared < string(right.EntityType)+"\x00"+right.Namespace+"\x00"+right.ExternalID {
		return -1
	}
	if string(left.EntityType)+"\x00"+left.Namespace+"\x00"+left.ExternalID ==
		string(right.EntityType)+"\x00"+right.Namespace+"\x00"+right.ExternalID {
		return 0
	}
	return 1
}

func upsertProviderLineage(
	values []store.ProviderIdentityLineage,
	value store.ProviderIdentityLineage,
) []store.ProviderIdentityLineage {
	values = removeProviderLineage(values, value.Namespace, value.ExternalID)
	values = append(values, value)
	slices.SortFunc(values, func(left, right store.ProviderIdentityLineage) int {
		return compareStrings(left.Namespace+"\x00"+left.ExternalID, right.Namespace+"\x00"+right.ExternalID)
	})
	return values
}

func removeProviderLineage(
	values []store.ProviderIdentityLineage,
	namespace string,
	externalID string,
) []store.ProviderIdentityLineage {
	return slices.DeleteFunc(values, func(value store.ProviderIdentityLineage) bool {
		return value.Namespace == namespace && value.ExternalID == externalID
	})
}

func providerAllocationLabel(values []store.LabelAllocation, namespace, externalID string) string {
	for _, value := range values {
		if value.Namespace == namespace && value.ExternalID == externalID {
			return value.ProviderLabel
		}
	}
	return "Unknown provider label"
}

func upsertProviderAllocation(
	values []store.LabelAllocation,
	value store.LabelAllocation,
) []store.LabelAllocation {
	for index := range values {
		if values[index].Namespace == value.Namespace && values[index].ExternalID == value.ExternalID {
			values[index] = value
			return values
		}
	}
	return append(values, value)
}

func stringValue(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}
	return *value
}

func compareStrings(left, right string) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}
