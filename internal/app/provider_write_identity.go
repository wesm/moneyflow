package app

import (
	"slices"

	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/provider"
	"github.com/wesm/moneyflow/internal/store"
)

func (service *Service) validateProviderMutation(
	snapshot EffectiveSnapshot,
	operation domain.Operation,
) error {
	service.mu.RLock()
	state := cloneProviderState(service.providerState)
	service.mu.RUnlock()
	if state.Binding == nil || state.Binding.Kind == "simplefin" {
		return nil
	}
	if state.Binding.Kind == "ynab" {
		policy := newYNABWritePolicy(snapshot.Committed, state.WriteRestrictions)
		if err := policy.validate(operation, providerOperationTransactionTargets(snapshot.Effective, operation)); err != nil {
			return err
		}
	}
	if (state.Binding.Kind != "monarch" && state.Binding.Kind != "ynab") || !supportedMonarchStagingOperation(operation.Type) {
		return provider.NewError(provider.CodeWriteUnsupported)
	}
	identities := providerWriteIdentityIndexes(state.Binding.Kind, snapshot.Committed.ExternalIdentities)
	allocations := providerWriteAllocationIndex(state.Allocations)
	merchants := merchantIndexByID(snapshot.Effective.Merchants)
	switch operation.Type {
	case domain.OperationCategoryAssign:
		if state.Binding.Kind == "ynab" && operation.Reassign.DestinationID == domain.UncategorizedCategoryID {
			return nil
		}
		if identities.external(domain.EntityKindCategory, operation.Reassign.DestinationID) == "" {
			return provider.NewError(provider.CodeWriteUnsupported)
		}
	case domain.OperationMerchantLabel:
		if merchantTransactionCount(snapshot.Effective, operation.Label.EntityID) == 0 {
			return provider.NewError(provider.CodeWriteUnsupported)
		}
		merchant, ok := merchantWithID(snapshot.Effective, operation.Label.EntityID)
		merchant.Label = operation.Label.Label
		merchant.CollisionKey = operation.Label.CollisionKey
		if !ok || validateNewProviderMerchantLabel(
			merchant.ID, merchant, allocations, identities, merchants,
		) != nil || providerLineageLabelCollision(merchant.Label, merchant.ID, state.Lineage) {
			return provider.NewError(provider.CodeWriteUnsupported)
		}
	case domain.OperationMerchantMerge:
		if merchantTransactionCount(snapshot.Effective, operation.Merge.SourceID) == 0 ||
			identities.external(domain.EntityKindMerchant, operation.Merge.DestinationID) == "" {
			return provider.NewError(provider.CodeWriteUnsupported)
		}
		return validateExistingMerchantDestination(
			snapshot, operation, operation.Merge.DestinationID, allocations, identities,
		)
	case domain.OperationMerchantReassign:
		destination := operation.Reassign.DestinationID
		if operation.Reassign.CreatedMerchant != nil {
			merchant := *operation.Reassign.CreatedMerchant
			if validateNewProviderMerchantLabel(merchant.ID, merchant, allocations, identities, merchants) != nil ||
				providerLineageLabelCollision(merchant.Label, merchant.ID, state.Lineage) {
				return provider.NewError(provider.CodeWriteUnsupported)
			}
		} else if identities.external(domain.EntityKindMerchant, destination) == "" {
			merchant, ok := merchantWithID(snapshot.Effective, destination)
			if !ok || validateNewProviderMerchantLabel(
				merchant.ID, merchant, allocations, identities, merchants,
			) != nil || providerLineageLabelCollision(merchant.Label, merchant.ID, state.Lineage) {
				return provider.NewError(provider.CodeWriteUnsupported)
			}
		} else {
			return validateExistingMerchantDestination(
				snapshot, operation, destination, allocations, identities,
			)
		}
	case domain.OperationTransactionHide:
	case domain.OperationTransactionDelete:
		for _, target := range operation.Targets {
			if identities.external(domain.EntityKindTransaction, target) == "" {
				return provider.NewError(provider.CodeWriteUnsupported)
			}
		}
	default:
		return provider.NewError(provider.CodeWriteUnsupported)
	}
	return nil
}

// validateExistingMerchantDestination rejects an edit whose destination a write could not address.
// Two edits need no such address: one that follows a pending rename of the destination, because
// the write uses the new name, and one that only returns transactions to their committed merchant.
func validateExistingMerchantDestination(
	snapshot EffectiveSnapshot,
	operation domain.Operation,
	destination domain.EntityID,
	allocations map[string]store.LabelAllocation,
	identities providerWriteIdentities,
) error {
	renamed := slices.ContainsFunc(snapshot.Journal[:snapshot.Cursor], func(pending domain.Operation) bool {
		return pending.Type == domain.OperationMerchantLabel && pending.Label.EntityID == destination
	})
	if renamed {
		return nil
	}
	targets := entityIDSet(providerOperationTransactionTargets(snapshot.Effective, operation))
	moves := slices.ContainsFunc(snapshot.Committed.Transactions, func(committed domain.TransactionRecord) bool {
		_, targeted := targets[committed.ID]
		return targeted && committed.MerchantID != destination
	})
	if !moves {
		return nil
	}
	_, err := existingProviderMerchantName(
		identities.external(domain.EntityKindMerchant, destination), allocations, identities,
	)
	return err
}

func supportedMonarchStagingOperation(kind domain.OperationType) bool {
	return supportedMonarchWriteOperation(kind) || kind == domain.OperationTransactionDelete
}

func (service *Service) validateProviderWriteIdle() error {
	service.mu.RLock()
	state := cloneProviderState(service.providerState)
	service.mu.RUnlock()
	if state.Write != nil {
		return provider.NewError(provider.CodeWriteInProgress)
	}
	return nil
}

func merchantTransactionCount(profile domain.CommittedProfile, id domain.EntityID) int {
	count := 0
	for _, transaction := range profile.Transactions {
		if transaction.MerchantID == id {
			count++
		}
	}
	return count
}

func providerLineageLabelCollision(
	label string,
	localID domain.EntityID,
	lineage []store.ProviderIdentityLineage,
) bool {
	key, err := domain.CollisionKey(label)
	if err != nil {
		return true
	}
	for _, value := range lineage {
		if value.Kind != domain.EntityKindMerchant || value.ProviderLabel == "" ||
			value.CurrentLocalID == localID {
			continue
		}
		lineageKey, collisionErr := domain.CollisionKey(value.ProviderLabel)
		if collisionErr == nil && lineageKey == key {
			return true
		}
	}
	return false
}
