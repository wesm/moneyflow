package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/provider"
	"github.com/wesm/moneyflow/internal/store"
)

// BuildProviderWritePlan compiles the active journal prefix into absolute, safely resendable
// provider updates. It is closed over its arguments and performs no I/O.
func BuildProviderWritePlan(inputs store.PrepareProviderWriteInputs) (store.PrepareProviderWritePlan, error) {
	snapshot := inputs.Snapshot.Clone()
	replayed, err := Replay(snapshot)
	if err != nil {
		return store.PrepareProviderWritePlan{}, err
	}
	if !supportsTransactionWriter(inputs.ProviderState.Binding) {
		return store.PrepareProviderWritePlan{}, provider.NewError(provider.CodeWriteUnsupported)
	}
	operations := replayed.Journal[:replayed.Cursor]
	items, groups, err := planAbsoluteWriteItems(
		replayed.Committed,
		replayed.Effective,
		operations,
		inputs.ProviderState,
		inputs.ProposedBatchID,
		inputs.ProposedItemIDs,
	)
	if err != nil {
		return store.PrepareProviderWritePlan{}, err
	}
	digest, err := digestProviderWriteOperations(operations)
	if err != nil {
		return store.PrepareProviderWritePlan{}, err
	}
	return store.PrepareProviderWritePlan{
		FrozenOperationIDs: operationIDs(operations), FrozenPrefixDigest: digest,
		Items: items, Groups: groups,
	}, nil
}

// CountProviderWriteItems validates the active prefix and returns the number of durable
// transaction items needed to prepare it. It uses the same planner path as preparation.
func CountProviderWriteItems(inputs store.PrepareProviderWriteInputs) (int, error) {
	snapshot := inputs.Snapshot.Clone()
	replayed, err := Replay(snapshot)
	if err != nil {
		return 0, err
	}
	if !supportsTransactionWriter(inputs.ProviderState.Binding) {
		return 0, provider.NewError(provider.CodeWriteUnsupported)
	}
	items, _, err := planAbsoluteWriteItems(
		replayed.Committed,
		replayed.Effective,
		replayed.Journal[:replayed.Cursor],
		inputs.ProviderState,
		"count-only",
		nil,
	)
	return len(items), err
}

type providerWriteTransactionPlan struct {
	kind         store.WriteItemKind
	transaction  domain.TransactionRecord
	operationIDs []string
	expectation  store.WriteExpectationKind
	merchantName string
	merchantID   domain.EntityID
	externalID   string
	groupKey     string
}

func planAbsoluteWriteItems(
	committed domain.CommittedProfile,
	effective domain.CommittedProfile,
	operations []domain.Operation,
	state store.ProviderState,
	batchID string,
	itemIDs []string,
) ([]store.WriteItem, []store.WriteItemGroup, error) {
	if batchID == "" {
		return nil, nil, errors.New("provider write plan: batch ID is empty")
	}
	attributions, err := providerWriteAttributions(committed, operations, state)
	if err != nil {
		return nil, nil, err
	}
	identities := providerWriteIdentityIndexes(state.Binding.Kind, committed.ExternalIdentities)
	allocations := providerWriteAllocationIndex(state.Allocations)
	committedTransactions := transactionRecordIndex(committed.Transactions)
	effectiveTransactions := transactionRecordIndex(effective.Transactions)
	committedMerchants := merchantIndexByID(committed.Merchants)
	effectiveMerchants := merchantIndexByID(effective.Merchants)

	plans := make([]providerWriteTransactionPlan, 0)
	for _, before := range committed.Transactions {
		transaction, exists := effectiveTransactions[before.ID]
		externalID := identities.external(domain.EntityKindTransaction, before.ID)
		if !exists {
			if externalID == "" {
				return nil, nil, provider.NewError(provider.CodeWriteUnsupported)
			}
			plans = append(plans, providerWriteTransactionPlan{
				kind: store.WriteItemDelete, transaction: before,
				operationIDs: append([]string(nil), attributions[before.ID]...),
				externalID:   externalID,
			})
			continue
		}
		merchantChanged := before.MerchantID != transaction.MerchantID ||
			committedMerchants[before.MerchantID].Label != effectiveMerchants[transaction.MerchantID].Label
		categoryChanged := before.CategoryID != transaction.CategoryID
		hiddenChanged := before.Hidden != transaction.Hidden
		if !merchantChanged && !categoryChanged && !hiddenChanged {
			continue
		}
		if externalID == "" {
			return nil, nil, provider.NewError(provider.CodeWriteUnsupported)
		}
		plan := providerWriteTransactionPlan{
			kind:         store.WriteItemUpdate,
			transaction:  transaction,
			operationIDs: append([]string(nil), attributions[transaction.ID]...),
			externalID:   externalID,
		}
		if merchantChanged {
			if err = planProviderMerchantWrite(
				&plan, transaction, operations, identities, allocations,
				state.Lineage, effectiveMerchants,
			); err != nil {
				return nil, nil, err
			}
		}
		if categoryChanged && identities.external(domain.EntityKindCategory, transaction.CategoryID) == "" &&
			(state.Binding.Kind != "ynab" || transaction.CategoryID != domain.UncategorizedCategoryID) {
			return nil, nil, provider.NewError(provider.CodeWriteUnsupported)
		}
		plans = append(plans, plan)
	}
	if err = requireProductiveStructuralWrites(operations, plans, committed, effective); err != nil {
		return nil, nil, err
	}
	slices.SortFunc(plans, func(left, right providerWriteTransactionPlan) int {
		if byExternalID := strings.Compare(left.externalID, right.externalID); byExternalID != 0 {
			return byExternalID
		}
		return strings.Compare(string(left.transaction.ID), string(right.transaction.ID))
	})
	if itemIDs != nil && len(plans) != len(itemIDs) {
		if len(plans) == 0 && len(itemIDs) == 0 {
			return nil, nil, nil
		}
		return nil, nil, errors.New("provider write plan: proposed item count differs from work")
	}
	items := make([]store.WriteItem, len(plans))
	for index, plan := range plans {
		before := committedTransactions[plan.transaction.ID]
		itemID := ""
		if itemIDs != nil {
			itemID = itemIDs[index]
		}
		item := store.WriteItem{
			ID: itemID, BatchID: batchID, Position: index,
			Kind:          plan.kind,
			TransactionID: plan.transaction.ID, TransactionExternalID: plan.externalID,
			OriginatingOperationIDs: append([]string(nil), plan.operationIDs...),
			Expectation:             plan.expectation,
			NewGroupKey:             plan.groupKey, State: store.WriteItemPending,
		}
		if plan.kind == store.WriteItemDelete {
			items[index] = item
			continue
		}
		if before.MerchantID != plan.transaction.MerchantID ||
			committedMerchants[before.MerchantID].Label != effectiveMerchants[plan.transaction.MerchantID].Label {
			item.RequestedMerchantLocalID = plan.merchantID
			item.RequestedMerchantName = stringPointer(plan.merchantName)
			if plan.expectation != store.WriteExpectationNew {
				item.ExpectedMerchantExternalID = identities.external(
					domain.EntityKindMerchant, plan.merchantID,
				)
			}
		}
		if before.CategoryID != plan.transaction.CategoryID {
			if state.Binding.Kind == "ynab" && plan.transaction.CategoryID == domain.UncategorizedCategoryID {
				item.ClearCategory = true
			} else {
				item.RequestedCategoryExternalID = stringPointer(
					identities.external(domain.EntityKindCategory, plan.transaction.CategoryID),
				)
			}
		}
		if before.Hidden != plan.transaction.Hidden {
			item.RequestedHidden = boolPointer(plan.transaction.Hidden)
		}
		items[index] = item
	}
	groups := providerWriteGroups(items)
	return items, groups, nil
}

func providerWriteAttributions(
	committed domain.CommittedProfile,
	operations []domain.Operation,
	state store.ProviderState,
) (map[domain.EntityID][]string, error) {
	policy := newYNABWritePolicy(committed, state.WriteRestrictions)
	attributions := make(map[domain.EntityID][]string)
	currentMerchant := make(map[domain.EntityID]domain.EntityID, len(committed.Transactions))
	merchantMembers := make(map[domain.EntityID]map[domain.EntityID]struct{})
	for _, transaction := range committed.Transactions {
		currentMerchant[transaction.ID] = transaction.MerchantID
		members := merchantMembers[transaction.MerchantID]
		if members == nil {
			members = make(map[domain.EntityID]struct{})
			merchantMembers[transaction.MerchantID] = members
		}
		members[transaction.ID] = struct{}{}
	}
	merchantLabels := make(map[domain.EntityID][]string)
	operationOrder := make(map[string]int, len(operations))
	for index, operation := range operations {
		if !supportedMonarchWriteOperation(operation.Type) {
			return nil, provider.NewError(provider.CodeWriteUnsupported)
		}
		if state.Binding.Kind == "ynab" {
			targets := operation.Targets
			var source domain.EntityID
			switch operation.Type {
			case domain.OperationMerchantLabel:
				source = operation.Label.EntityID
			case domain.OperationMerchantMerge:
				source = operation.Merge.SourceID
			}
			if source != "" {
				targets = make([]domain.EntityID, 0, len(merchantMembers[source]))
				for id := range merchantMembers[source] {
					targets = append(targets, id)
				}
			}
			if err := policy.validate(operation, targets); err != nil {
				return nil, err
			}
		}
		operationOrder[operation.ID] = index
		switch operation.Type {
		case domain.OperationMerchantLabel:
			merchantID := operation.Label.EntityID
			merchantLabels[merchantID] = append(merchantLabels[merchantID], operation.ID)
			for transactionID := range merchantMembers[merchantID] {
				attributions[transactionID] = append(attributions[transactionID], operation.ID)
			}
		case domain.OperationMerchantMerge:
			source := operation.Merge.SourceID
			destination := operation.Merge.DestinationID
			for transactionID := range merchantMembers[source] {
				attributions[transactionID] = append(attributions[transactionID], operation.ID)
				moveProviderWriteMember(currentMerchant, merchantMembers, transactionID, destination)
			}
		case domain.OperationMerchantReassign:
			for _, transactionID := range operation.Targets {
				attributions[transactionID] = append(attributions[transactionID], operation.ID)
				moveProviderWriteMember(
					currentMerchant, merchantMembers, transactionID, operation.Reassign.DestinationID,
				)
			}
		case domain.OperationCategoryAssign, domain.OperationTransactionHide:
			for _, transactionID := range operation.Targets {
				attributions[transactionID] = append(attributions[transactionID], operation.ID)
			}
		case domain.OperationTransactionDelete:
			for _, transactionID := range operation.Targets {
				attributions[transactionID] = append(attributions[transactionID], operation.ID)
				if merchantID, exists := currentMerchant[transactionID]; exists {
					delete(merchantMembers[merchantID], transactionID)
					delete(currentMerchant, transactionID)
				}
			}
		}
	}
	for transactionID, merchantID := range currentMerchant {
		labels := merchantLabels[merchantID]
		if len(labels) == 0 {
			continue
		}
		attributions[transactionID] = mergeProviderWriteAttributions(
			attributions[transactionID], labels, operationOrder,
		)
	}
	return attributions, nil
}

func moveProviderWriteMember(
	current map[domain.EntityID]domain.EntityID,
	members map[domain.EntityID]map[domain.EntityID]struct{},
	transactionID domain.EntityID,
	destination domain.EntityID,
) {
	source := current[transactionID]
	delete(members[source], transactionID)
	if members[destination] == nil {
		members[destination] = make(map[domain.EntityID]struct{})
	}
	members[destination][transactionID] = struct{}{}
	current[transactionID] = destination
}

func mergeProviderWriteAttributions(
	left []string,
	right []string,
	operationOrder map[string]int,
) []string {
	seen := make(map[string]struct{}, len(left)+len(right))
	merged := make([]string, 0, len(left)+len(right))
	for _, values := range [][]string{left, right} {
		for _, operationID := range values {
			if _, exists := seen[operationID]; exists {
				continue
			}
			seen[operationID] = struct{}{}
			merged = append(merged, operationID)
		}
	}
	slices.SortFunc(merged, func(first, second string) int {
		return operationOrder[first] - operationOrder[second]
	})
	return merged
}

func supportedMonarchWriteOperation(kind domain.OperationType) bool {
	switch kind {
	case domain.OperationMerchantLabel, domain.OperationMerchantMerge,
		domain.OperationMerchantReassign, domain.OperationCategoryAssign,
		domain.OperationTransactionHide, domain.OperationTransactionDelete:
		return true
	default:
		return false
	}
}

func supportsTransactionWriter(binding *store.ProviderBinding) bool {
	return binding != nil && (binding.Kind == "monarch" || binding.Kind == "ynab")
}

func planProviderMerchantWrite(
	plan *providerWriteTransactionPlan,
	transaction domain.TransactionRecord,
	operations []domain.Operation,
	identities providerWriteIdentities,
	allocations map[string]store.LabelAllocation,
	lineage []store.ProviderIdentityLineage,
	merchants map[domain.EntityID]domain.Merchant,
) error {
	plan.merchantID = transaction.MerchantID
	merchant := merchants[transaction.MerchantID]
	merchantExternalID := identities.external(domain.EntityKindMerchant, transaction.MerchantID)
	plan.expectation = store.WriteExpectationExisting
	for _, operation := range operations {
		if !slices.Contains(plan.operationIDs, operation.ID) {
			continue
		}
		switch operation.Type {
		case domain.OperationMerchantLabel:
			if operation.Label.EntityID == transaction.MerchantID {
				plan.expectation = store.WriteExpectationNew
				plan.merchantName = merchant.Label
				plan.groupKey = "merchant\x00" + string(transaction.MerchantID) + "\x00" + merchant.CollisionKey
			}
		case domain.OperationMerchantMerge:
			if operation.Merge.DestinationID == transaction.MerchantID &&
				plan.expectation != store.WriteExpectationNew {
				plan.expectation = store.WriteExpectationMergeDestination
			}
		case domain.OperationMerchantReassign:
			if operation.Reassign.DestinationID == transaction.MerchantID && merchantExternalID == "" {
				plan.expectation = store.WriteExpectationNew
				plan.merchantName = merchant.Label
				plan.groupKey = "merchant\x00" + string(transaction.MerchantID) + "\x00" + merchant.CollisionKey
			}
		}
	}
	if plan.expectation == store.WriteExpectationNew {
		if err := validateNewProviderMerchantLabel(transaction.MerchantID, merchant, allocations, identities, merchants); err != nil {
			return err
		}
		if providerLineageLabelCollision(merchant.Label, transaction.MerchantID, lineage) {
			return provider.NewError(provider.CodeWriteUnsupported)
		}
		return nil
	}
	name, err := existingProviderMerchantName(merchantExternalID, allocations, identities)
	plan.merchantName = name
	return err
}

// ambiguousMerchantNameError reports a Monarch merchant that a write cannot address. Monarch takes
// a merchant by name, and another active merchant has the same one.
type ambiguousMerchantNameError struct{ name string }

func (ambiguousMerchantNameError) Error() string {
	return "more than one provider merchant has the requested name"
}

func (ambiguousMerchantNameError) Unwrap() error {
	return provider.NewError(provider.CodeWriteUnsupported)
}

// existingProviderMerchantName returns the name a write uses for an existing provider merchant.
// Staging and planning share it, so only a later provider change can make a staged edit unwritable.
func existingProviderMerchantName(
	externalID string,
	allocations map[string]store.LabelAllocation,
	identities providerWriteIdentities,
) (string, error) {
	if externalID == "" {
		return "", provider.NewError(provider.CodeWriteUnsupported)
	}
	allocation := allocations[externalIdentityKey(
		providerNamespace(identities.providerKind, domain.EntityKindMerchant), externalID,
	)]
	if allocation.ProviderLabel == "" {
		return "", provider.NewError(provider.CodeWriteUnsupported)
	}
	if identities.providerKind == "monarch" &&
		providerLabelHasActiveCollision(allocation.ProviderLabel, externalID, allocations, identities) {
		return "", ambiguousMerchantNameError{name: allocation.ProviderLabel}
	}
	return allocation.ProviderLabel, nil
}

func validateNewProviderMerchantLabel(
	localID domain.EntityID,
	merchant domain.Merchant,
	allocations map[string]store.LabelAllocation,
	identities providerWriteIdentities,
	merchants map[domain.EntityID]domain.Merchant,
) error {
	key, err := domain.CollisionKey(merchant.Label)
	if err != nil {
		return provider.NewError(provider.CodeWriteUnsupported)
	}
	for _, allocation := range allocations {
		if allocation.Kind != domain.EntityKindMerchant || allocation.ProviderLabel == "" {
			continue
		}
		providerKey, collisionErr := domain.CollisionKey(allocation.ProviderLabel)
		if collisionErr == nil && providerKey == key {
			owner := identities.local(domain.EntityKindMerchant, allocation.ExternalID)
			// A retired or no-longer-mapped owner may be recreated by an exact
			// reassignment. Response validation still rejects any active owner.
			if owner != "" && owner != localID {
				previous, exists := merchants[owner]
				if !exists || !previous.Retired {
					return provider.NewError(provider.CodeWriteUnsupported)
				}
			}
		}
	}
	return nil
}

func providerLabelHasActiveCollision(
	label string,
	externalID string,
	allocations map[string]store.LabelAllocation,
	identities providerWriteIdentities,
) bool {
	key, err := domain.CollisionKey(label)
	if err != nil {
		return true
	}
	for _, allocation := range allocations {
		if allocation.Kind != domain.EntityKindMerchant || allocation.ExternalID == externalID {
			continue
		}
		candidate, candidateErr := domain.CollisionKey(allocation.ProviderLabel)
		if candidateErr == nil && candidate == key &&
			identities.local(domain.EntityKindMerchant, allocation.ExternalID) != "" {
			return true
		}
	}
	return false
}

func requireProductiveStructuralWrites(
	operations []domain.Operation,
	plans []providerWriteTransactionPlan,
	committed domain.CommittedProfile,
	effective domain.CommittedProfile,
) error {
	for _, operation := range operations {
		if operation.Type != domain.OperationMerchantLabel && operation.Type != domain.OperationMerchantMerge {
			continue
		}
		productive := false
		for _, plan := range plans {
			if slices.Contains(plan.operationIDs, operation.ID) {
				productive = true
				break
			}
		}
		if !productive {
			merchantID := operation.Targets[0]
			if operation.Merge != nil {
				merchantID = operation.Merge.SourceID
			}
			vacuous := merchantTransactionCount(committed, merchantID) > 0 &&
				merchantTransactionCount(effective, merchantID) == 0
			if !vacuous {
				return provider.NewError(provider.CodeWriteUnsupported)
			}
		}
	}
	return nil
}

func providerWriteGroups(items []store.WriteItem) []store.WriteItemGroup {
	indexes := make(map[string]int)
	groups := make([]store.WriteItemGroup, 0)
	for index := range items {
		if items[index].Expectation != store.WriteExpectationNew || items[index].NewGroupKey == "" {
			continue
		}
		groupIndex, exists := indexes[items[index].NewGroupKey]
		if !exists {
			groupIndex = len(groups)
			indexes[items[index].NewGroupKey] = groupIndex
			groups = append(groups, store.WriteItemGroup{
				Key: items[index].NewGroupKey, LeaderItemID: items[index].ID,
			})
			items[index].GroupLeader = true
		}
		groups[groupIndex].ItemIDs = append(groups[groupIndex].ItemIDs, items[index].ID)
	}
	return groups
}

type providerWriteIdentities struct {
	providerKind string
	byLocal      map[string]string
	byExternal   map[string]domain.EntityID
}

func providerWriteIdentityIndexes(providerKind string, values []domain.ExternalIdentity) providerWriteIdentities {
	result := providerWriteIdentities{providerKind: providerKind, byLocal: make(map[string]string), byExternal: make(map[string]domain.EntityID)}
	for _, value := range values {
		if value.Namespace != providerNamespace(providerKind, value.EntityType) {
			continue
		}
		result.byLocal[string(value.EntityType)+"\x00"+string(value.EntityID)] = value.ExternalID
		result.byExternal[string(value.EntityType)+"\x00"+value.ExternalID] = value.EntityID
	}
	return result
}

func (identities providerWriteIdentities) external(kind domain.EntityKind, id domain.EntityID) string {
	return identities.byLocal[string(kind)+"\x00"+string(id)]
}

func (identities providerWriteIdentities) local(kind domain.EntityKind, externalID string) domain.EntityID {
	return identities.byExternal[string(kind)+"\x00"+externalID]
}

func providerWriteAllocationIndex(values []store.LabelAllocation) map[string]store.LabelAllocation {
	result := make(map[string]store.LabelAllocation, len(values))
	for _, value := range values {
		result[externalIdentityKey(value.Namespace, value.ExternalID)] = value
	}
	return result
}

func transactionRecordIndex(values []domain.TransactionRecord) map[domain.EntityID]domain.TransactionRecord {
	result := make(map[domain.EntityID]domain.TransactionRecord, len(values))
	for _, value := range values {
		result[value.ID] = value
	}
	return result
}

func merchantIndexByID(values []domain.Merchant) map[domain.EntityID]domain.Merchant {
	result := make(map[domain.EntityID]domain.Merchant, len(values))
	for _, value := range values {
		result[value.ID] = value
	}
	return result
}

func operationIDs(values []domain.Operation) []string {
	result := make([]string, len(values))
	for index := range values {
		result[index] = values[index].ID
	}
	return result
}

func digestProviderWriteOperations(values []domain.Operation) (string, error) {
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func stringPointer(value string) *string { return &value }
func boolPointer(value bool) *bool       { return &value }
