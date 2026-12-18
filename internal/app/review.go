package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/wesm/moneyflow/internal/domain"
	profilereplay "github.com/wesm/moneyflow/internal/replay"
)

// MaxReviewTargetLimit bounds one explicit operation-detail request.
const MaxReviewTargetLimit = 400

var reviewOperationLabels = map[domain.OperationType]string{
	domain.OperationMerchantLabel:     "Rename merchant",
	domain.OperationMerchantMerge:     "Merge merchants",
	domain.OperationMerchantReassign:  "Reassign merchant",
	domain.OperationCategoryAssign:    "Change category",
	domain.OperationCategoryCreate:    "Create category",
	domain.OperationCategoryLabel:     "Rename category",
	domain.OperationCategoryMove:      "Move category",
	domain.OperationCategoryMerge:     "Merge categories",
	domain.OperationCategoryDelete:    "Delete category",
	domain.OperationGroupCreate:       "Create group",
	domain.OperationGroupLabel:        "Rename group",
	domain.OperationGroupMerge:        "Merge groups",
	domain.OperationGroupDelete:       "Delete group",
	domain.OperationTransactionDelete: "Delete transaction",
}

// ReviewOperationLabel returns the shared renderer-facing label for one journal operation type.
// A hide operation reads "Hide transactions" when it hides its targets and "Show transactions"
// when it restores them; hides is ignored for every other type.
func ReviewOperationLabel(operationType domain.OperationType, hides bool) string {
	if operationType == domain.OperationTransactionHide {
		if hides {
			return "Hide transactions"
		}
		return "Show transactions"
	}
	if label, ok := reviewOperationLabels[operationType]; ok {
		return label
	}
	return "Unknown change"
}

// ReviewWindow requests one bounded target window for a named operation. Preview, when
// positive, also attaches each active operation's first Preview targets to its summary.
type ReviewWindow struct {
	OperationID string
	Offset      int
	Limit       int
	Preview     int
}

func (window ReviewWindow) valid() bool {
	return window.Offset >= 0 && window.Limit >= 0 && window.Limit <= MaxReviewTargetLimit &&
		window.Preview >= 0 && window.Preview <= MaxReviewTargetLimit
}

// ReviewOperation summarizes one active or inactive journal unit.
type ReviewOperation struct {
	OperationID    string
	Sequence       int64
	Type           domain.OperationType
	Label          string
	Active         bool
	AffectedCount  int
	Before         string
	After          string
	TaxonomyEffect string
	Annotation     string
	// Targets holds an active operation's first ReviewWindow.Preview affected rows.
	Targets []ReviewTarget
}

// ReviewTarget is one bounded transaction row affected by a reviewed operation.
type ReviewTarget struct {
	TransactionID domain.EntityID
	Date          domain.Date
	Merchant      string
	Category      string
	Amount        domain.Money
	Hidden        bool
}

// ReviewProjection contains summaries first and optional bounded target details.
type ReviewProjection struct {
	Revision           uint64
	Pending            PendingSummary
	Operations         []ReviewOperation
	ActiveOperations   []ReviewOperation
	InactiveOperations []ReviewOperation
	Targets            []ReviewTarget
	Window             Window
}

// Review returns the current journal summary and, when requested, one target window.
func (service *Service) Review(
	ctx context.Context,
	expected uint64,
	window ReviewWindow,
) (ReviewProjection, error) {
	service.interactions.Lock()
	defer service.interactions.Unlock()
	if _, err := service.refreshLocked(ctx); err != nil {
		return ReviewProjection{}, err
	}
	snapshot, err := service.effectiveSnapshot()
	if err != nil {
		return ReviewProjection{}, mapAppError(err, service.Revision())
	}
	if expected != snapshot.Revision {
		return ReviewProjection{}, newAppError(
			AppRevisionConflict, snapshot.Revision, errors.New("review revision is stale"),
		)
	}
	if !window.valid() {
		return ReviewProjection{}, newAppError(
			AppInvalidOperation, snapshot.Revision, errors.New("review window is invalid"),
		)
	}
	if window.Limit == 0 {
		window.Limit = DefaultWindowLimit
	}
	projection, targets, found, err := buildReviewProjection(
		snapshot, service.cachedPendingSummary(), window,
	)
	if err != nil {
		return ReviewProjection{}, newAppError(AppStoreCorrupt, snapshot.Revision, err)
	}
	if window.OperationID == "" {
		return projection, nil
	}
	if !found {
		return ReviewProjection{}, newAppError(
			AppInvalidTarget, snapshot.Revision, errors.New("review operation is missing"),
		)
	}
	start := window.Offset
	for _, operation := range projection.Operations {
		if operation.OperationID == window.OperationID {
			start = min(start, operation.AffectedCount)
			break
		}
	}
	projection.Window = Window{Offset: start, Limit: window.Limit, Count: len(targets)}
	projection.Targets = targets
	return projection, nil
}

// targetSpan selects the affected targets numbered [offset, offset+limit) for one operation.
type targetSpan struct {
	offset int
	limit  int
}

// reviewSpan picks the targets one operation lists: the requested window for the detail
// operation, otherwise the preview for an active operation, otherwise none.
func reviewSpan(operation domain.Operation, active bool, window ReviewWindow) targetSpan {
	if operation.ID == window.OperationID {
		return targetSpan{offset: window.Offset, limit: window.Limit}
	}
	if active {
		return targetSpan{limit: window.Preview}
	}
	return targetSpan{}
}

func buildReviewProjection(
	snapshot EffectiveSnapshot,
	pending PendingSummary,
	window ReviewWindow,
) (ReviewProjection, []ReviewTarget, bool, error) {
	projection := ReviewProjection{
		Revision: snapshot.Revision, Pending: pending,
		Operations: make([]ReviewOperation, 0, len(snapshot.Journal)),
	}
	var detailTargets []ReviewTarget
	detailFound := window.OperationID == ""
	var survivors map[domain.EntityID]struct{}
	for index := range snapshot.Cursor {
		opType := snapshot.Journal[index].Type
		if opType == domain.OperationMerchantLabel || opType == domain.OperationMerchantMerge {
			survivors = make(map[domain.EntityID]struct{}, len(snapshot.Effective.Transactions))
			for _, transaction := range snapshot.Effective.Transactions {
				survivors[transaction.ID] = struct{}{}
			}
			break
		}
	}
	stepper := profilereplay.NewStepper(snapshot.Committed)
	for index, operation := range snapshot.Journal {
		active := index < snapshot.Cursor
		filterSurvivors := active &&
			(operation.Type == domain.OperationMerchantLabel || operation.Type == domain.OperationMerchantMerge)
		affectedCount, affectedWindow := affectedOperationSummary(
			stepper, survivors, operation, filterSurvivors,
			reviewSpan(operation, active, window),
		)
		var preview []ReviewTarget
		if operation.ID == window.OperationID {
			detailFound = true
			detailTargets = affectedWindow
		} else if active && window.Preview > 0 {
			preview = affectedWindow
		}
		hides := operation.Type == domain.OperationTransactionHide &&
			!steppedFirstTargetHidden(stepper, operation.Targets)
		beforeVal := reviewBeforeValue(stepper.Profile(), operation, hides)
		if err := stepper.Apply(operation); err != nil {
			return ReviewProjection{}, nil, false, fmt.Errorf("review operation[%d]: %w", index, err)
		}
		afterVal, effect := reviewAfterValue(stepper.Profile(), operation, hides)
		summary := ReviewOperation{
			OperationID: operation.ID, Sequence: operation.Sequence, Type: operation.Type,
			Label:  ReviewOperationLabel(operation.Type, hides),
			Active: active, AffectedCount: affectedCount,
			Before: beforeVal, After: afterVal, TaxonomyEffect: effect, Targets: preview,
		}
		if filterSurvivors && affectedCount == 0 {
			summary.Annotation = "affects 0 transactions"
		}
		projection.Operations = append(projection.Operations, summary)
		if summary.Active {
			projection.ActiveOperations = append(projection.ActiveOperations, summary)
		} else {
			projection.InactiveOperations = append(projection.InactiveOperations, summary)
		}
	}
	return projection, detailTargets, detailFound, nil
}

func affectedOperationSummary(
	stepper *profilereplay.Stepper,
	survivors map[domain.EntityID]struct{},
	operation domain.Operation,
	filterSurvivors bool,
	span targetSpan,
) (int, []ReviewTarget) {
	count := 0
	var ids []domain.EntityID
	stepper.VisitAffected(operation, func(id domain.EntityID) bool {
		if filterSurvivors {
			if _, exists := survivors[id]; !exists {
				return true
			}
		}
		if span.limit > 0 {
			ids = append(ids, id)
		}
		count++
		return true
	})
	if span.offset >= len(ids) {
		return count, nil
	}
	return count, reviewTargets(stepper, ids, span)
}

func reviewBeforeValue(
	before domain.CommittedProfile,
	operation domain.Operation,
	hides bool,
) string {
	switch operation.Type {
	case domain.OperationMerchantLabel, domain.OperationMerchantMerge:
		return merchantLabel(before, operation.Targets[0])
	case domain.OperationCategoryLabel, domain.OperationCategoryMove,
		domain.OperationCategoryMerge, domain.OperationCategoryDelete:
		return categoryLabel(before, operation.Targets[0])
	case domain.OperationGroupLabel, domain.OperationGroupMerge, domain.OperationGroupDelete:
		return groupLabel(before, operation.Targets[0])
	case domain.OperationTransactionHide:
		beforeLabel, _, _ := hideReviewValues(hides)
		return beforeLabel
	default:
		return ""
	}
}

func reviewAfterValue(
	after domain.CommittedProfile,
	operation domain.Operation,
	hides bool,
) (string, string) {
	switch operation.Type {
	case domain.OperationMerchantLabel, domain.OperationMerchantMerge:
		return merchantReviewAfter(after, operation), "merchant"
	case domain.OperationCategoryAssign, domain.OperationCategoryCreate:
		return categoryDestinationLabel(after, operation), "category"
	case domain.OperationCategoryLabel, domain.OperationCategoryMove,
		domain.OperationCategoryMerge, domain.OperationCategoryDelete:
		return categoryReviewAfter(after, operation), "category"
	case domain.OperationGroupCreate:
		return operation.Create.Label, "group"
	case domain.OperationGroupLabel, domain.OperationGroupMerge, domain.OperationGroupDelete:
		return groupReviewAfter(after, operation), "group"
	case domain.OperationMerchantReassign:
		return merchantLabel(after, operation.Reassign.DestinationID), "merchant"
	case domain.OperationTransactionHide:
		_, afterLabel, effect := hideReviewValues(hides)
		return afterLabel, effect
	default:
		return "", ""
	}
}

func hideReviewValues(hides bool) (string, string, string) {
	if hides {
		return "Visible", "Hidden", ""
	}
	return "Hidden", "Visible", ""
}

func merchantReviewAfter(profile domain.CommittedProfile, operation domain.Operation) string {
	if operation.Label != nil {
		return operation.Label.Label
	}
	if operation.Merge != nil {
		return merchantLabel(profile, operation.Merge.DestinationID)
	}
	return ""
}

func categoryReviewAfter(profile domain.CommittedProfile, operation domain.Operation) string {
	switch {
	case operation.Label != nil:
		return operation.Label.Label
	case operation.Move != nil:
		return groupLabel(profile, operation.Move.DestinationID)
	case operation.Merge != nil:
		return categoryLabel(profile, operation.Merge.DestinationID)
	case operation.Delete != nil:
		return categoryLabel(profile, operation.Delete.ReplacementID)
	default:
		return ""
	}
}

func groupReviewAfter(profile domain.CommittedProfile, operation domain.Operation) string {
	switch {
	case operation.Label != nil:
		return operation.Label.Label
	case operation.Merge != nil:
		return groupLabel(profile, operation.Merge.DestinationID)
	case operation.Delete != nil:
		return groupLabel(profile, operation.Delete.ReplacementID)
	default:
		return ""
	}
}

func categoryDestinationLabel(profile domain.CommittedProfile, operation domain.Operation) string {
	if operation.Create != nil {
		return operation.Create.Label
	}
	if operation.Reassign != nil {
		return categoryLabel(profile, operation.Reassign.DestinationID)
	}
	return ""
}

func merchantLabel(profile domain.CommittedProfile, id domain.EntityID) string {
	merchant, _ := merchantWithID(profile, id)
	return merchant.Label
}

func categoryLabel(profile domain.CommittedProfile, id domain.EntityID) string {
	category, _ := categoryWithID(profile, id)
	return category.Label
}

func groupLabel(profile domain.CommittedProfile, id domain.EntityID) string {
	group, _ := groupWithID(profile, id)
	return group.Label
}

// reviewTargets lists the span of the affected transactions in the transaction list's default
// order, newest first and then by identifier, so the review reads like the list it changes.
func reviewTargets(
	stepper *profilereplay.Stepper,
	ids []domain.EntityID,
	span targetSpan,
) []ReviewTarget {
	seen := make(map[domain.EntityID]struct{}, len(ids))
	rows := make([]domain.TransactionRecord, 0, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		if tx, ok := stepper.Transaction(id); ok {
			rows = append(rows, tx)
		}
	}
	if span.offset >= len(rows) {
		return nil
	}
	slices.SortFunc(rows, func(left, right domain.TransactionRecord) int {
		if comparison := right.Date.Compare(left.Date); comparison != 0 {
			return comparison
		}
		return strings.Compare(string(left.ID), string(right.ID))
	})
	rows = rows[span.offset:min(len(rows), span.offset+span.limit)]
	profile := stepper.Profile()
	merchants := make(map[domain.EntityID]string, len(profile.Merchants))
	categories := make(map[domain.EntityID]string, len(profile.Categories))
	for _, merchant := range profile.Merchants {
		merchants[merchant.ID] = merchant.Label
	}
	for _, category := range profile.Categories {
		categories[category.ID] = category.Label
	}
	result := make([]ReviewTarget, 0, len(rows))
	for _, transaction := range rows {
		result = append(result, ReviewTarget{
			TransactionID: transaction.ID, Date: transaction.Date,
			Merchant: merchants[transaction.MerchantID],
			Category: categories[transaction.CategoryID], Amount: transaction.Amount,
			Hidden: transaction.Hidden,
		})
	}
	return result
}
