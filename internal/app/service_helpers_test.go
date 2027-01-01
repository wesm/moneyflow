package app

// These methods give tests direct access to steps that the browser reaches through Project.

// ToggleSelection toggles one stable identity and returns the smallest exact value.
func (service *Service) ToggleSelection(
	state AnalyticalState,
	value SelectionValue,
	kind IdentityKind,
	identity string,
) (SelectionValue, error) {
	currencies := service.selectionCurrencies(state, value)
	_, current, err := service.identitiesForState(state, currencies)
	if err != nil {
		return value, err
	}
	target := RowTarget{Kind: kind, Identity: identity}
	return service.toggleSelection(state, value, target, current, currencies)
}

// ToggleAllSelection selects or clears the complete current result.
func (service *Service) ToggleAllSelection(
	state AnalyticalState,
	value SelectionValue,
) (SelectionValue, error) {
	currencies := service.selectionCurrencies(state, value)
	_, current, err := service.identitiesForState(state, currencies)
	if err != nil {
		return value, err
	}
	return service.toggleAllSelection(state, value, current, currencies)
}

// CapabilitiesForState returns action availability for one exact analytical state.
func (service *Service) CapabilitiesForState(state ViewState) []Capability {
	snapshot, err := service.effectiveSnapshot()
	if err != nil {
		return nil
	}
	return service.capabilitiesForStateSnapshot(snapshot, state)
}
