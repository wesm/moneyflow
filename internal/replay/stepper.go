package replay

import "github.com/wesm/moneyflow/internal/domain"

// Stepper advances a cloned committed profile through stored journal operations in place using
// replay indexes, avoiding per-operation cloning, sorting, and full-profile validation.
type Stepper struct {
	profile domain.CommittedProfile
	indexes replayIndexes
}

// NewStepper clones committed once and indexes its transactions and active collision keys.
func NewStepper(committed domain.CommittedProfile) *Stepper {
	profile := committed.Clone()
	return &Stepper{
		profile: profile,
		indexes: newReplayIndexes(profile),
	}
}

// Profile returns the current stepped profile view. Deleted transactions remain in the backing
// slice until compacted; callers reading transactions by ID should use Transaction or VisitAffected.
func (s *Stepper) Profile() domain.CommittedProfile {
	return s.profile
}

// Transaction returns the current non-deleted transaction record for id in O(1).
func (s *Stepper) Transaction(id domain.EntityID) (domain.TransactionRecord, bool) {
	position, ok := s.indexes.transactions[id]
	if !ok {
		return domain.TransactionRecord{}, false
	}
	return s.profile.Transactions[position], true
}

// Apply advances the stepper in place by one validated stored operation.
func (s *Stepper) Apply(operation domain.Operation) error {
	return applyOperationForReplay(&s.profile, operation, s.indexes)
}

// VisitAffected visits live transactions touched by operation against the stepper's current state.
// Returning false stops the visit.
func (s *Stepper) VisitAffected(operation domain.Operation, visit func(domain.EntityID) bool) {
	switch operation.Type {
	case domain.OperationMerchantReassign, domain.OperationCategoryAssign,
		domain.OperationTransactionHide, domain.OperationTransactionDelete:
		visitEntityIDs(operation.Targets, visit)
	case domain.OperationCategoryCreate:
		if len(operation.Targets) == 1 && operation.Targets[0] == operation.Create.EntityID {
			return
		}
		visitEntityIDs(operation.Targets, visit)
	case domain.OperationMerchantLabel, domain.OperationMerchantMerge:
		s.visitLiveTransactions(visit, func(t domain.TransactionRecord) bool {
			return t.MerchantID == operation.Targets[0]
		})
	case domain.OperationCategoryLabel, domain.OperationCategoryMove,
		domain.OperationCategoryMerge, domain.OperationCategoryDelete:
		s.visitLiveTransactions(visit, func(t domain.TransactionRecord) bool {
			return t.CategoryID == operation.Targets[0]
		})
	case domain.OperationGroupLabel, domain.OperationGroupMerge, domain.OperationGroupDelete:
		categories := make(map[domain.EntityID]bool)
		for _, category := range s.profile.Categories {
			if category.GroupID == operation.Targets[0] {
				categories[category.ID] = true
			}
		}
		s.visitLiveTransactions(visit, func(t domain.TransactionRecord) bool {
			return categories[t.CategoryID]
		})
	}
}

func (s *Stepper) visitLiveTransactions(
	visit func(domain.EntityID) bool,
	match func(domain.TransactionRecord) bool,
) {
	for _, transaction := range s.profile.Transactions {
		if _, deleted := s.indexes.deletedTransactions[transaction.ID]; deleted {
			continue
		}
		if match(transaction) && !visit(transaction.ID) {
			return
		}
	}
}

// AffectedTransactionIDs returns every transaction ID touched by the active operations slice
// against committed. When every operation names exact transaction targets, it avoids cloning
// committed; otherwise it performs one indexed in-place pass.
func AffectedTransactionIDs(
	committed domain.CommittedProfile,
	operations []domain.Operation,
) map[domain.EntityID]struct{} {
	result := make(map[domain.EntityID]struct{})
	direct := true
	for _, operation := range operations {
		if !operationHasExactTransactionTargets(operation) {
			direct = false
			break
		}
		for _, target := range operation.Targets {
			result[target] = struct{}{}
		}
	}
	if direct {
		return result
	}
	clear(result)
	stepper := NewStepper(committed)
	for _, operation := range operations {
		stepper.VisitAffected(operation, func(id domain.EntityID) bool {
			result[id] = struct{}{}
			return true
		})
		_ = stepper.Apply(operation)
	}
	return result
}

func operationHasExactTransactionTargets(operation domain.Operation) bool {
	switch operation.Type {
	case domain.OperationMerchantReassign,
		domain.OperationCategoryAssign,
		domain.OperationTransactionHide,
		domain.OperationTransactionDelete:
		return true
	case domain.OperationCategoryCreate:
		if operation.Create == nil {
			return false
		}
		for _, target := range operation.Targets {
			if target == operation.Create.EntityID {
				return false
			}
		}
		return true
	case domain.OperationMerchantLabel,
		domain.OperationMerchantMerge,
		domain.OperationCategoryLabel,
		domain.OperationCategoryMove,
		domain.OperationCategoryMerge,
		domain.OperationCategoryDelete,
		domain.OperationGroupCreate,
		domain.OperationGroupLabel,
		domain.OperationGroupMerge,
		domain.OperationGroupDelete:
		return false
	default:
		return false
	}
}
