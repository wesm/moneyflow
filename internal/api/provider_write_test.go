package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/app"
	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/provider"
	"github.com/wesm/moneyflow/internal/store"
)

func TestProviderWriteRoutesAreProtectedAndCredentialBlind(t *testing.T) {
	t.Parallel()

	fixture := newProviderAPIFixture(t, "/", 3)
	response := requestServer(t, fixture.server, http.MethodGet, "/api/v1/provider/write-status", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var status ProviderWriteStatusResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &status))
	assert.Equal(t, ProviderWriteSchemaVersion, status.Version)
	assert.Equal(t, "1", status.Revision)
	assert.Equal(t, "1", status.Generation)
	assert.Empty(t, status.BatchVersion)
	assert.NotContains(t, response.Body.String(), "subscription-example")
	assert.NotContains(t, response.Body.String(), "Example Merchant")

	for _, endpoint := range []string{
		"pause", "resume", "reconcile", "reconcile/confirm",
	} {
		response = requestJSON(t, fixture.server, "/api/v1/provider/write/"+endpoint, map[string]any{})
		assert.Equal(t, http.StatusForbidden, response.Code, endpoint)
	}
}

func TestProviderWriteProblemsNeverEchoControlInput(t *testing.T) {
	t.Parallel()

	fixture := newProviderAPIFixture(t, "/", 3)
	forbidden := "private-batch-version-do-not-echo"
	response := requestProtectedJSON(t, fixture.server, "/api/v1/provider/write/pause",
		ProviderWriteControlBody{
			Version: ProviderWriteSchemaVersion, ExpectedBatchVersion: forbidden,
		})
	require.NotEqual(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), forbidden)
	assert.NotContains(t, response.Body.String(), "Example Merchant")
	assert.NotContains(t, response.Body.String(), "subscription-example")
}

func TestProviderWriteControlsRequireABatchVersion(t *testing.T) {
	t.Parallel()

	fixture := newProviderAPIFixture(t, "/", 3)
	control := ProviderWriteControlBody{Version: ProviderWriteSchemaVersion, ExpectedBatchVersion: "0"}
	for endpoint, body := range map[string]any{
		"pause": control, "resume": control,
		"reconcile": ProviderWriteReconcileBody{
			ProviderWriteControlBody: control, Window: Window{Limit: 20},
		},
	} {
		response := requestProtectedJSON(t, fixture.server, "/api/v1/provider/write/"+endpoint, body)
		assert.Equal(t, http.StatusUnprocessableEntity, response.Code, "%s: %s", endpoint, response.Body.String())
	}
}

func TestProviderCommitReturnsPreparedBatchAndStartsWebWorker(t *testing.T) {
	t.Parallel()

	fixture := newProviderAPIFixture(t, "/", 3)
	fixture.source.enableWrites()
	state := app.DefaultViewState()
	state.Current.Mode = domain.ResultModeDetail
	query, err := EncodeViewQuery(state)
	require.NoError(t, err)
	view := projectPersistentViewForQuery(t, fixture.server, query)
	require.NotEmpty(t, view.DetailRows)

	mutatedResponse := requestProtectedJSON(t, fixture.server, "/api/v1/mutations", MutationBody{
		Version: MutationSchemaVersion, ExpectedRevision: view.Revision,
		Query: query, Selection: view.Selection, Action: app.ActionToggleHidden,
		Target: &TransitionTarget{Kind: app.IdentityTransaction, Identity: view.DetailRows[0].Identity},
		Input:  MutationInput{}, Window: Window{Limit: 200},
	})
	require.Equal(t, http.StatusOK, mutatedResponse.Code, mutatedResponse.Body.String())
	var mutated MutationResponse
	require.NoError(t, json.Unmarshal(mutatedResponse.Body.Bytes(), &mutated))

	committedResponse := requestProtectedJSON(t, fixture.server, "/api/v1/commit", CommitBody{
		Version: MutationSchemaVersion, ExpectedRevision: mutated.Revision,
		ReviewedRevision: mutated.Revision, Query: query,
		Selection: mutated.Projection.Selection, Window: Window{Limit: 200},
	})
	require.Equal(t, http.StatusOK, committedResponse.Code, committedResponse.Body.String())
	var committed MutationResponse
	require.NoError(t, json.Unmarshal(committedResponse.Body.Bytes(), &committed))
	require.NotNil(t, committed.ProviderWrite)
	assert.Equal(t, string(store.WritePhaseWriting), committed.ProviderWrite.Phase)
	assert.Equal(t, 1, committed.ProviderWrite.Total)
	// A running batch names the revision it was prepared at, which its finalization follows.
	prepared := committed.ProviderWrite.PreparedRevision
	require.NotEmpty(t, prepared)
	assert.Equal(t, 1, committed.Pending.ActiveOperations)
	assert.NotContains(t, committedResponse.Body.String(), "transaction-example")

	// The commit started exactly one background write; wait for it to return.
	fixture.server.workers.Wait()
	assert.Equal(t, 1, fixture.source.writeCount())
	for range 2 {
		status := providerWriteStatusResponse(t, fixture.server)
		assert.Empty(t, status.Phase)
		assert.Empty(t, status.BatchVersion)
		assert.Equal(t, 1, status.Total)
		assert.Equal(t, 1, status.Completed)
		assert.Zero(t, status.Remaining)
		assert.Empty(t, status.Actions)
		completedAt, parseErr := time.Parse(time.RFC3339Nano, status.CompletedAt)
		require.NoError(t, parseErr, "completed_at is a timestamp")
		assert.False(t, completedAt.IsZero())
		// The write committed the revision after the one it was prepared at.
		assert.Equal(t, nextRevision(t, prepared), status.CompletedRevision)
		assert.Empty(t, status.PreparedRevision, "only an active batch has a prepared revision")
	}

	// A later edit must not inherit the previous batch's completion record.
	view = projectPersistentViewForQuery(t, fixture.server, query)
	mutatedResponse = requestProtectedJSON(t, fixture.server, "/api/v1/mutations", MutationBody{
		Version: MutationSchemaVersion, ExpectedRevision: view.Revision,
		Query: query, Selection: view.Selection, Action: app.ActionToggleHidden,
		Target: &TransitionTarget{Kind: app.IdentityTransaction, Identity: view.DetailRows[0].Identity},
		Input:  MutationInput{}, Window: Window{Limit: 200},
	})
	require.Equal(t, http.StatusOK, mutatedResponse.Code, mutatedResponse.Body.String())
	next := providerWriteStatusResponse(t, fixture.server)
	assert.Empty(t, next.CompletedAt)
	assert.Zero(t, next.Completed)
	// A client that last saw the batch running can still tell that it finished.
	assert.Equal(t, nextRevision(t, prepared), next.CompletedRevision)
}

func nextRevision(t *testing.T, revision string) string {
	t.Helper()
	parsed, err := strconv.ParseUint(revision, 10, 64)
	require.NoError(t, err, "revision %q is a decimal integer", revision)
	return strconv.FormatUint(parsed+1, 10)
}

func providerWriteStatusResponse(t *testing.T, server *Server) ProviderWriteStatusResponse {
	t.Helper()
	response := requestServer(t, server, http.MethodGet, "/api/v1/provider/write-status", nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var status ProviderWriteStatusResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &status))
	return status
}

func TestProviderWriteStatusActionsArePhaseSpecific(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status app.ProviderWriteStatus
		want   []string
	}{
		{name: "writing", status: app.ProviderWriteStatus{Phase: store.WritePhaseWriting, OwnerInstanceID: "owner"}, want: []string{"pause"}},
		{name: "paused", status: app.ProviderWriteStatus{Phase: store.WritePhasePaused}, want: []string{"resume", "reconcile"}},
		{name: "retryable", status: app.ProviderWriteStatus{Phase: store.WritePhaseAttentionRequired, AttentionClass: store.WriteAttentionRetryable}, want: []string{"resume", "reconcile"}},
		{name: "reconcile only", status: app.ProviderWriteStatus{Phase: store.WritePhaseAttentionRequired, AttentionClass: store.WriteAttentionReconcileOnly}, want: []string{"reconcile"}},
		{name: "unknown without recovery", status: app.ProviderWriteStatus{Phase: store.WritePhaseAttentionRequired, AttentionClass: store.WriteAttentionReconcileOnly, AttentionReason: store.WriteAttentionOutcomeUnknown, ResumeTarget: store.WriteResumeWriting}, want: []string{"reconcile"}},
		{name: "unknown with recovery", status: app.ProviderWriteStatus{Phase: store.WritePhaseAttentionRequired, AttentionClass: store.WriteAttentionReconcileOnly, AttentionReason: store.WriteAttentionOutcomeUnknown, ResumeTarget: store.WriteResumeWriting, CanCheckOutcome: true}, want: []string{"resume", "reconcile"}},
		{name: "confirmation", status: app.ProviderWriteStatus{Phase: store.WritePhaseReconcileConfirmationRequired}, want: []string{"confirm"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			wire := providerWriteStatusToWire(7, 5, test.status)
			assert.Equal(t, test.want, wire.Actions)
		})
	}
}

func projectPersistentViewForQuery(t testing.TB, server *Server, query string) Projection {
	t.Helper()
	response := requestJSON(t, server, "/api/v1/view", ViewBody{
		Query: query, Window: Window{Limit: 200},
	})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var projection Projection
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &projection))
	return projection
}

type apiProviderWriter struct{ source *apiProviderSource }

func (writer apiProviderWriter) ProbeIdentity(_ context.Context) (provider.ProfileIdentity, error) {
	writer.source.mu.Lock()
	defer writer.source.mu.Unlock()
	return writer.source.identity, nil
}

func (writer apiProviderWriter) UpdateTransaction(
	_ context.Context,
	update provider.TransactionUpdate,
) (provider.TransactionUpdateResult, error) {
	writer.source.mu.Lock()
	writer.source.writes++
	writer.source.mu.Unlock()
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

func (writer apiProviderWriter) DeleteTransaction(
	_ context.Context,
	externalID string,
) (provider.TransactionDeleteResult, error) {
	writer.source.mu.Lock()
	writer.source.writes++
	writer.source.mu.Unlock()
	return provider.TransactionDeleteResult{TransactionExternalID: externalID}, nil
}

func TestProviderWriteStatusCarriesWhyABackgroundRunStopped(t *testing.T) {
	t.Parallel()

	wire := providerWriteStatusToWire(7, 5, app.ProviderWriteStatus{
		Phase: store.WritePhaseWriting,
		RunFailure: &app.ProviderWriteRunFailure{
			Code: string(app.AppStoreBusy), Detail: "The profile is busy. Try again.",
		},
	})

	require.NotNil(t, wire.RunFailure)
	assert.Equal(t, ProviderWriteRunFailure{
		Code: string(app.AppStoreBusy), Detail: "The profile is busy. Try again.",
	}, *wire.RunFailure)
	assert.Nil(t, providerWriteStatusToWire(7, 5, app.ProviderWriteStatus{}).RunFailure)
}

// recordingReconciler records each reconcile and confirmation it runs and answers every one with
// a stale-write failure.
type recordingReconciler struct{ calls *[]string }

func (reconciler recordingReconciler) StopAndReconcileProviderWrite(
	_ context.Context,
	profileID string,
	request app.ProviderWriteReconcileRequest,
) (app.ProviderWriteResult, error) {
	*reconciler.calls = append(*reconciler.calls,
		fmt.Sprintf("reconcile %s version=%d", profileID, request.ExpectedVersion))
	return app.ProviderWriteResult{}, &app.AppError{Code: app.AppProviderWriteStale}
}

func (reconciler recordingReconciler) ConfirmProviderWriteReconcile(
	_ context.Context,
	profileID string,
	request app.ProviderWriteReconcileRequest,
) (app.ProviderWriteResult, error) {
	*reconciler.calls = append(*reconciler.calls, fmt.Sprintf("confirm %s version=%d token=%s",
		profileID, request.ExpectedVersion, request.ConfirmationToken))
	return app.ProviderWriteResult{}, &app.AppError{Code: app.AppProviderWriteStale}
}

func TestAHostReconcilerRunsTheReconcileAndConfirmOperations(t *testing.T) {
	t.Parallel()
	service, err := app.NewService([]domain.Transaction{apiTransaction(t)})
	require.NoError(t, err)
	var calls []string
	server, err := New(Config{
		Resolver: resolverForService(testProfileID, service), BasePath: "/", Version: "test",
		HostAdmission: true, Reconciler: recordingReconciler{calls: &calls},
	})
	require.NoError(t, err)
	path := "/api/v1/profiles/" + testProfileID + "/provider/write/reconcile"
	body := ProviderWriteReconcileBody{
		ProviderWriteControlBody: ProviderWriteControlBody{Version: "1", ExpectedBatchVersion: "7"},
		Window:                   Window{Limit: 50},
	}

	reconciled := requestJSON(t, server, path, body)
	confirmed := requestJSON(t, server, path+"/confirm", ProviderWriteConfirmationBody{
		ProviderWriteReconcileBody: body, ConfirmationToken: "token-example",
	})

	assert.Equal(t, http.StatusConflict, reconciled.Code, reconciled.Body.String())
	assert.Equal(t, http.StatusConflict, confirmed.Code, confirmed.Body.String())
	assert.Equal(t, []string{
		"reconcile " + testProfileID + " version=7",
		"confirm " + testProfileID + " version=7 token=token-example",
	}, calls)
}
