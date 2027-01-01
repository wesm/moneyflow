// Package store defines the application-owned durable profile boundary.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/wesm/moneyflow/internal/domain"
)

// Profile persists one committed profile and its revision-checked operation journal.
type Profile interface {
	CurrentRevision(context.Context) (uint64, error)
	Load(context.Context) (domain.ProfileSnapshot, error)
	LoadProfileTransfer(context.Context) (ProfileTransfer, error)
	InstallProfileTransfer(context.Context, ProfileTransfer) error
	CreateSeededProfile(context.Context, domain.CommittedProfile) (uint64, error)
	Append(context.Context, uint64, domain.Operation) (uint64, error)
	MoveCursor(context.Context, uint64, int) (uint64, error)
	CancelHide(context.Context, uint64, []domain.EntityID) (uint64, error)
	Fold(context.Context, uint64, FoldPlan) (uint64, error)
	ProviderState(context.Context) (ProviderState, error)
	AcquireProviderOperationLease(context.Context, ProviderOperationLease, time.Time) (ProviderOperationLease, bool, error)
	RenewProviderOperationLease(context.Context, string, ProviderOperationKind, time.Time, time.Time) (bool, error)
	ReleaseProviderOperationLease(context.Context, string, ProviderOperationKind) error
	ProviderWriteState(context.Context) (ProviderWriteState, error)
	PrepareProviderWrite(context.Context, PrepareProviderWriteRequest, PrepareProviderWritePlanner) (PrepareProviderWriteCommit, error)
	ClaimProviderWriteItems(context.Context, ClaimProviderWriteRequest) ([]WriteItem, error)
	RecordProviderWriteResult(context.Context, RecordProviderWriteResultRequest) (WriteBatch, error)
	RecordProviderWriteOutcomes(context.Context, []ProviderWriteOutcomeAudit) error
	ParkProviderWrite(context.Context, ParkProviderWriteRequest) (WriteBatch, error)
	ResumeProviderWrite(context.Context, ResumeProviderWriteRequest) (WriteBatch, error)
	FinalizeProviderWrite(context.Context, FinalizeProviderWriteRequest, FinalizeProviderWritePlanner) (FinalizeProviderWriteCommit, error)
	ReconcileProviderWrite(context.Context, ReconcileProviderWriteRequest, RefreshPlanner) (RefreshCommit, error)
	// Refresh-only wrappers remain during the port while callers move to the generalized lease.
	AcquireRefreshLease(context.Context, RefreshLease, time.Time) (RefreshLease, bool, error)
	RenewRefreshLease(context.Context, string, time.Time, time.Time) (bool, error)
	ReleaseRefreshLease(context.Context, string) error
	RecordRefreshAttempt(context.Context, string, time.Time, time.Time) error
	RecordRefreshFailure(context.Context, RefreshFailure) error
	ClearProviderReconnectFailure(context.Context) error
	ApplyProviderRefresh(context.Context, AtomicRefreshRequest, RefreshPlanner) (RefreshCommit, error)
	// LastFullProviderRefresh reads the advisory time of the last complete-history refresh.
	// It returns the zero time when the record is missing or unreadable.
	LastFullProviderRefresh() time.Time
	// RecordFullProviderRefresh atomically replaces the advisory complete-history refresh time.
	RecordFullProviderRefresh(time.Time) error
	LoadAmazonState(context.Context) (AmazonImportState, error)
	LoadAmazonMatchSource(context.Context) (AmazonMatchSourceState, error)
	ApplyAmazonImport(context.Context, AtomicAmazonImportRequest, AmazonImportPlanner) (AmazonImportCommit, error)
	LoadCSVSettings(context.Context) (*CSVSettings, error)
	ApplyCSVImport(context.Context, int, CSVImportPlanner) (CSVImportResult, error)
	Close() error
}

// AmazonSettings binds one local Amazon profile to exact-money and optional taxonomy settings.
type AmazonSettings struct {
	Currency                domain.Currency
	Scale                   uint8
	TaxonomySourceProfileID string
	CreatedAt               time.Time
}

// AmazonOrderItem is one durable Amazon source-ledger row.
type AmazonOrderItem struct {
	LocalTransactionID  domain.EntityID
	SourceIdentity      string
	OrderID             string
	ASIN                string
	ASINLessKey         string
	ProductName         string
	OrderDate           domain.Date
	Quantity            int64
	AmountMinor         int64
	UnitPriceMinor      *int64
	Currency            domain.Currency
	Scale               uint8
	OrderStatus         string
	ShipmentStatus      string
	IdentityFingerprint string
	FullFingerprint     string
	Retired             bool
	LocalAccountID      domain.EntityID
	LocalMerchantID     domain.EntityID
	LocalCategoryID     domain.EntityID
	LocalNotes          string
	LocalHidden         bool
}

// AmazonImportHistory is one counts-only operational import record.
type AmazonImportHistory struct {
	ImportID                 string
	StartedAt                time.Time
	CompletedAt              time.Time
	SourceRevision           uint64
	ResultingRevision        uint64
	CandidateDigest          string
	FileCount                int
	LogicalRecordCount       int
	BlankRecordCount         int
	CancelledRecordCount     int
	InsertedCount            int
	UpdatedCount             int
	RestoredCount            int
	RetiredCount             int
	UnchangedCount           int
	RemovedJournalTargets    int
	RemovedJournalOperations int
}

// AmazonImportState contains every persisted input exposed to the pure import planner.
type AmazonImportState struct {
	Snapshot    domain.ProfileSnapshot
	Settings    *AmazonSettings
	Items       []AmazonOrderItem
	Allocations []LabelAllocation
}

// DeletedItems finds the purchases the user deleted. Every purchase Amazon reports has a
// transaction until then, and an import never retires a deleted one, so the mark lasts.
func (state AmazonImportState) DeletedItems() map[domain.EntityID]struct{} {
	held := make(map[domain.EntityID]struct{}, len(state.Snapshot.Committed.Transactions))
	for _, transaction := range state.Snapshot.Committed.Transactions {
		held[transaction.ID] = struct{}{}
	}
	deleted := make(map[domain.EntityID]struct{})
	for _, item := range state.Items {
		if _, exists := held[item.LocalTransactionID]; !exists && !item.Retired {
			deleted[item.LocalTransactionID] = struct{}{}
		}
	}
	return deleted
}

// AmazonMatchSourceState is the narrow committed-only source used by cross-profile matching.
type AmazonMatchSourceState struct {
	Revision uint64
	Settings AmazonSettings
	Items    []AmazonOrderItem
}

// ProposedAmazonIDs contains opaque identities generated inside the store boundary.
type ProposedAmazonIDs struct {
	TransactionIDs   []domain.EntityID
	AccountIDs       []domain.EntityID
	MerchantIDs      []domain.EntityID
	SourceIdentities []string
	GroupIDs         []domain.EntityID
	CategoryIDs      []domain.EntityID
}

// AmazonIDCounts bounds the opaque identities generated for one planner invocation.
type AmazonIDCounts struct {
	Transactions, Accounts, Merchants, Sources, Groups, Categories int
}

// AmazonImportPlan is the complete deterministic state produced by the pure planner.
type AmazonImportPlan struct {
	Committed      domain.CommittedProfile
	Journal        []domain.Operation
	Cursor         int
	KnownDrills    []domain.DrillIdentity
	Settings       *AmazonSettings
	Items          []AmazonOrderItem
	Allocations    []LabelAllocation
	History        AmazonImportHistory
	SemanticChange bool
}

// AmazonImportPlanner computes one closed import plan without store or I/O access.
type AmazonImportPlanner func(AmazonImportState, ProposedAmazonIDs) (AmazonImportPlan, error)

// AtomicAmazonImportRequest carries operational metadata and bounded ID demand.
type AtomicAmazonImportRequest struct {
	ImportID        string
	StartedAt       time.Time
	ImportedAt      time.Time
	CandidateDigest string
	ProposedCounts  AmazonIDCounts
}

// AmazonImportCommit reports the semantic result installed by an atomic import.
type AmazonImportCommit struct {
	PreviousRevision uint64
	Revision         uint64
	SemanticChange   bool
	History          AmazonImportHistory
}

// ProviderBinding locks one local profile to one remote provider profile.
type ProviderBinding struct {
	Kind            string
	Namespace       string
	RemoteProfileID string
	Currency        domain.Currency
	Scale           uint8
	BoundAt         time.Time
}

// RefreshState is counts-only provider bookkeeping. Generation changes only after a fold.
type RefreshState struct {
	Generation           uint64
	LastAttempt          time.Time
	LastSuccess          time.Time
	NextEligible         time.Time
	StatusCode           string
	ImportedTransactions int
	RemovedTransactions  int
}

// ProviderOperationKind identifies the one provider network operation coordinated by a lease.
type ProviderOperationKind string

// Supported provider operation lease purposes.
const (
	ProviderOperationRefresh   ProviderOperationKind = "refresh"
	ProviderOperationWrite     ProviderOperationKind = "write"
	ProviderOperationReconcile ProviderOperationKind = "reconcile"
)

// ProviderOperationLease coordinates provider network work without providing correctness.
type ProviderOperationLease struct {
	OwnerID   string
	Renderer  string
	Kind      ProviderOperationKind
	ExpiresAt time.Time
}

// RefreshLease is the compatibility projection used by the existing refresh orchestrator.
type RefreshLease struct {
	OwnerID   string
	Renderer  string
	ExpiresAt time.Time
}

// LabelAllocation preserves one provider identity's sticky display-label decision.
type LabelAllocation struct {
	Kind             domain.EntityKind
	Namespace        string
	ExternalID       string
	BaseCollisionKey string
	DisplayLabel     string
	ProviderLabel    string
	SuffixToken      string
	Unsuffixed       bool
}

// ProviderWriteRestriction is a committed mutation restriction on a stable local entity.
type ProviderWriteRestriction struct {
	Kind     domain.EntityKind
	EntityID domain.EntityID
	Reason   string
}

// ProviderState is a short-lived projection of provider metadata and pristine eligibility.
type ProviderState struct {
	Revision          uint64
	Binding           *ProviderBinding
	Refresh           RefreshState
	Lease             *ProviderOperationLease
	Allocations       []LabelAllocation
	Lineage           []ProviderIdentityLineage
	Write             *WriteBatchStatus
	LastWrite         LastWriteSummary
	Pristine          bool
	WriteRestrictions []ProviderWriteRestriction
}

// Clone returns independently owned provider state for a pure callback boundary.
func (state ProviderState) Clone() ProviderState {
	if state.Binding != nil {
		binding := *state.Binding
		state.Binding = &binding
	}
	if state.Lease != nil {
		lease := *state.Lease
		state.Lease = &lease
	}
	state.Allocations = append([]LabelAllocation(nil), state.Allocations...)
	state.Lineage = append([]ProviderIdentityLineage(nil), state.Lineage...)
	state.WriteRestrictions = append([]ProviderWriteRestriction(nil), state.WriteRestrictions...)
	if state.Write != nil {
		write := state.Write.Clone()
		state.Write = &write
	}
	return state
}

// RefreshFailure records allowlisted operational failure bookkeeping.
type RefreshFailure struct {
	OwnerID      string
	Code         string
	AttemptedAt  time.Time
	NextEligible time.Time
}

// RefreshInputs contains every authoritative value a refresh planner may consult.
type RefreshInputs struct {
	Snapshot          domain.ProfileSnapshot
	CreatesBinding    bool
	Binding           *ProviderBinding
	Refresh           RefreshState
	Allocations       []LabelAllocation
	Lineage           []ProviderIdentityLineage
	Candidate         domain.ImportSnapshot
	ProposedIDs       map[string]domain.EntityID
	ProposedSuffixes  map[string]string
	ObservedAt        time.Time
	YNABSplits        []YNABTransactionSplit
	WriteRestrictions []ProviderWriteRestriction
}

// YNABTransactionSplit is one provider-owned split row attached to a committed parent transaction.
type YNABTransactionSplit struct {
	ParentTransactionID           domain.EntityID
	Position                      int
	ExternalID                    string
	AmountMilliunits              int64
	AmountMinor                   int64
	Memo                          string
	PayeeExternalID               string
	PayeeLabel                    string
	CategoryExternalID            string
	CategoryLabel                 string
	TransferAccountExternalID     string
	TransferTransactionExternalID string
}

// RefreshPlan is the complete logical state produced by one pure refresh calculation.
type RefreshPlan struct {
	Committed         domain.CommittedProfile
	Effective         domain.CommittedProfile
	Journal           []domain.Operation
	Cursor            int
	KnownDrills       []domain.DrillIdentity
	Allocations       []LabelAllocation
	Lineage           []ProviderIdentityLineage
	Summary           RefreshSummary
	YNABSplits        []YNABTransactionSplit
	WriteRestrictions []ProviderWriteRestriction
	SemanticChange    bool
}

// RefreshSummary contains counts safe for durable status and logs.
type RefreshSummary struct {
	ImportedAccounts        int
	ImportedMerchants       int
	ImportedGroups          int
	ImportedCategories      int
	ImportedTransactions    int
	RemovedTransactions     int
	RemovedOperations       int
	RemovedTargets          int
	RetainedOperations      int
	RebasedHideTargets      int
	DiscardedRedoOperations int
}

// RefreshPlanner deterministically produces a complete refresh plan without store access.
type RefreshPlanner func(RefreshInputs) (RefreshPlan, error)

// AtomicRefreshRequest carries a validated provider observation into the atomic fold.
type AtomicRefreshRequest struct {
	ExpectedGeneration uint64
	LeaseOwnerID       string
	Binding            *ProviderBinding
	Candidate          domain.ImportSnapshot
	ProposedIDs        map[string]domain.EntityID
	ProposedSuffixes   map[string]string
	ObservedAt         time.Time
}

// RefreshCommit reports the two semantic versions and counts committed by a refresh.
type RefreshCommit struct {
	Revision       uint64
	Generation     uint64
	Summary        RefreshSummary
	SemanticChange bool
}

// RefreshApplier is the narrow atomic provider-fold capability.
type RefreshApplier interface {
	ApplyProviderRefresh(context.Context, AtomicRefreshRequest, RefreshPlanner) (RefreshCommit, error)
}

// FoldPlan is the validated application result to commit atomically.
type FoldPlan struct {
	ReviewedRevision   uint64
	ActiveOperationIDs []string
	Effective          domain.CommittedProfile
	KnownDrills        []domain.DrillIdentity
}

// Clone returns a plan with independently owned slices and effective state.
func (plan FoldPlan) Clone() FoldPlan {
	plan.ActiveOperationIDs = append([]string(nil), plan.ActiveOperationIDs...)
	plan.Effective = plan.Effective.Clone()
	plan.KnownDrills = append([]domain.DrillIdentity(nil), plan.KnownDrills...)
	return plan
}

// Validate checks the plan against the revision used for the fold transaction.
func (plan FoldPlan) Validate(expectedRevision uint64) error {
	if plan.ReviewedRevision != expectedRevision {
		return errors.New("validate fold plan: reviewed revision does not match expectation")
	}
	seenOperations := make(map[string]struct{}, len(plan.ActiveOperationIDs))
	for _, operationID := range plan.ActiveOperationIDs {
		if operationID == "" {
			return errors.New("validate fold plan: active operation ID is empty")
		}
		if _, exists := seenOperations[operationID]; exists {
			return errors.New("validate fold plan: active operation IDs are not unique")
		}
		seenOperations[operationID] = struct{}{}
	}
	if err := plan.Effective.Validate(); err != nil {
		return fmt.Errorf("validate fold plan: effective profile: %w", err)
	}
	previous := ""
	for index, identity := range plan.KnownDrills {
		canonical, err := canonicalDrillIdentity(identity)
		if err != nil {
			return fmt.Errorf("validate fold plan: known drill[%d]: %w", index, err)
		}
		if index > 0 && canonical <= previous {
			return errors.New("validate fold plan: known drills are not strictly sorted and unique")
		}
		previous = canonical
	}
	return nil
}

func canonicalDrillIdentity(identity domain.DrillIdentity) (string, error) {
	return identity.CanonicalKey()
}
