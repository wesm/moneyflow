package app

import "slices"

// ActionID identifies one renderer-neutral application action.
type ActionID string

// ActionScope identifies which interaction layer owns an action.
type ActionScope string

const (
	// ScopeAnalytical marks durable query and navigation transitions.
	ScopeAnalytical ActionScope = "analytical"
	// ScopeSelection marks transient selection transitions.
	ScopeSelection ActionScope = "selection"
	// ScopeCursor marks renderer-local cursor actions.
	ScopeCursor ActionScope = "cursor"
	// ScopeOverlay marks renderer-local overlay actions.
	ScopeOverlay ActionScope = "overlay"
)

const (
	// ActionCursorUp moves the renderer-local cursor toward the first row.
	ActionCursorUp ActionID = "cursor.up"
	// ActionCursorDown moves the renderer-local cursor toward the last row.
	ActionCursorDown ActionID = "cursor.down"
	// ActionCursorHome moves the renderer-local cursor to the first row.
	ActionCursorHome ActionID = "cursor.home"
	// ActionCursorEnd moves the renderer-local cursor to the last row.
	ActionCursorEnd ActionID = "cursor.end"
	// ActionCursorPageUp moves the renderer-local cursor up one visible page of rows.
	ActionCursorPageUp ActionID = "cursor.page-up"
	// ActionCursorPageDown moves the renderer-local cursor down one visible page of rows.
	ActionCursorPageDown ActionID = "cursor.page-down"
	// ActionCycleGrouping cycles the active aggregate grouping.
	ActionCycleGrouping ActionID = "view.cycle-grouping"
	// ActionSetGrouping shows one named top-level grouping.
	ActionSetGrouping ActionID = "view.set-grouping"
	// ActionSetSubGrouping breaks the drilled rows down by one named dimension.
	ActionSetSubGrouping ActionID = "view.set-subgrouping"
	// ActionSetCurrency restricts the view to one currency and scale.
	ActionSetCurrency ActionID = "view.set-currency"
	// ActionShowDetail opens the all-transactions detail view.
	ActionShowDetail ActionID = "view.show-detail"
	// ActionFindDuplicates opens duplicate discovery when available.
	ActionFindDuplicates ActionID = "view.find-duplicates"
	// ActionSwitchAccounts opens the account aggregate directly.
	ActionSwitchAccounts ActionID = "view.switch-accounts"
	// ActionDrill enters the focused aggregate row.
	ActionDrill ActionID = "view.drill"
	// ActionBack returns to the analytical parent.
	ActionBack ActionID = "view.back"
	// ActionBackTo returns to one breadcrumb level of the drill path.
	ActionBackTo ActionID = "view.back-to"
	// ActionChooseTime opens the period chooser.
	ActionChooseTime ActionID = "time.choose"
	// ActionToggleTime groups the view by time, or cycles the unit of rows grouped by time.
	ActionToggleTime ActionID = "time.toggle-granularity"
	// ActionClearTime removes the active time period.
	ActionClearTime ActionID = "time.clear-period"
	// ActionPreviousPeriod moves the active time period backward.
	ActionPreviousPeriod ActionID = "time.previous-period"
	// ActionNextPeriod moves the active time period forward.
	ActionNextPeriod ActionID = "time.next-period"
	// ActionSetPeriod sets the view's period to one range or to all time.
	ActionSetPeriod ActionID = "time.set-period"
	// ActionCycleSort advances the active sort field.
	ActionCycleSort ActionID = "sort.cycle"
	// ActionReverseSort reverses the active sort direction.
	ActionReverseSort ActionID = "sort.reverse"
	// ActionSetSort sorts by one named field.
	ActionSetSort ActionID = "sort.set"
	// ActionShowInfo opens transaction information when available.
	ActionShowInfo ActionID = "transaction.show-info"
	// ActionEditMerchant edits merchant values when available.
	ActionEditMerchant ActionID = "transaction.edit-merchant"
	// ActionEditCategory edits category values when available.
	ActionEditCategory ActionID = "transaction.edit-category"
	// ActionManageCategories opens category management when available.
	ActionManageCategories ActionID = "category.manage"
	// ActionManageGroups opens category-group management when available.
	ActionManageGroups ActionID = "category-group.manage"
	// ActionToggleHidden changes the focused hidden flag when available.
	ActionToggleHidden ActionID = "transaction.toggle-hidden"
	// ActionDeleteTransaction deletes the focused transaction when available.
	ActionDeleteTransaction ActionID = "transaction.delete"
	// ActionToggleSelection toggles the focused stable identity.
	ActionToggleSelection ActionID = "selection.toggle"
	// ActionToggleSelectAll toggles all identities in the current result.
	ActionToggleSelectAll ActionID = "selection.toggle-all"
	// ActionOpenFilters opens the filter overlay.
	ActionOpenFilters ActionID = "overlay.filters"
	// ActionOpenSearch opens the search overlay.
	ActionOpenSearch ActionID = "overlay.search"
	// ActionReviewChanges opens pending-change review when available.
	ActionReviewChanges ActionID = "changes.review"
	// ActionExport opens transaction export when available.
	ActionExport ActionID = "transactions.export"
	// ActionUndo reverts the latest pending edit when available.
	ActionUndo ActionID = "changes.undo"
	// ActionRedo reapplies the latest undone edit when available.
	ActionRedo ActionID = "changes.redo"
	// ActionRefreshProvider reconciles one provider snapshot. A Monarch refresh reads the recent
	// window unless complete history is due; see ManualRefreshScope.
	ActionRefreshProvider ActionID = "provider.refresh"
	// ActionRefreshProviderHistory reconciles a Monarch profile's complete history.
	ActionRefreshProviderHistory ActionID = "provider.refresh-history"
	// ActionOpenHelp opens the shortcut help overlay.
	ActionOpenHelp ActionID = "overlay.help"
	// ActionApplySearch applies committed search text.
	ActionApplySearch ActionID = "search.apply"
	// ActionApplyFilters applies staged filters.
	ActionApplyFilters ActionID = "filters.apply"
)

// ActionDefinition is shared by action routing, help, and capabilities.
type ActionDefinition struct {
	ID          ActionID
	KeyDisplay  string
	Description string
	Category    string
	Scope       ActionScope
	Implemented bool
}

var readOnlyActions = []ActionDefinition{
	{ActionCursorUp, "↑/k", "Move cursor up", "", ScopeCursor, true},
	{ActionCursorDown, "↓/j", "Move cursor down", "", ScopeCursor, true},
	{ActionCursorHome, "Home/T", "Move to first row", "Views", ScopeCursor, true},
	{ActionCursorEnd, "End/B", "Move to last row", "Views", ScopeCursor, true},
	{ActionCursorPageUp, "PgUp", "Move up one page", "Views", ScopeCursor, true},
	{ActionCursorPageDown, "PgDn", "Move down one page", "Views", ScopeCursor, true},
	{ActionCycleGrouping, "g", "Cycle grouping (Merchant→Category→Group→Account→Time)", "Views", ScopeAnalytical, true},
	{ActionSetGrouping, "1-5", "Group by Merchant, Category, Group, Account, or Time", "Views", ScopeAnalytical, true},
	{ActionSetSubGrouping, "", "Break down the drilled rows by a dimension", "", ScopeAnalytical, true},
	{ActionSetCurrency, "", "Show one currency", "", ScopeAnalytical, true},
	{ActionShowDetail, "d", "View all transactions (detail view)", "Views", ScopeAnalytical, true},
	{ActionFindDuplicates, "D", "Find duplicate transactions", "Views", ScopeAnalytical, true},
	{ActionSwitchAccounts, "A", "View account aggregation (direct)", "Views", ScopeAnalytical, true},
	{ActionDrill, "enter", "Drill down into selected item", "Views", ScopeAnalytical, true},
	{ActionBack, "esc", "Go back (restores cursor and sort preferences)", "Views", ScopeAnalytical, true},
	{ActionBackTo, "", "Return to a breadcrumb level", "Views", ScopeAnalytical, true},
	{ActionChooseTime, "p", "Choose a year, month, day, or all time", "Time", ScopeOverlay, true},
	{ActionToggleTime, "t", "Group by time / cycle Year→Month→Day", "Time", ScopeAnalytical, true},
	{ActionClearTime, "a", "Clear time period selection", "Time", ScopeAnalytical, true},
	{ActionPreviousPeriod, "←", "Previous time period (when drilled into time)", "Time", ScopeAnalytical, true},
	{ActionNextPeriod, "→", "Next time period (when drilled into time)", "Time", ScopeAnalytical, true},
	{ActionSetPeriod, "", "Set the time period", "", ScopeAnalytical, true},
	{ActionCycleSort, "s", "Toggle sort field (count/amount/date)", "Sorting", ScopeAnalytical, true},
	{ActionReverseSort, "v", "Reverse sort direction", "Sorting", ScopeAnalytical, true},
	{ActionSetSort, "", "Sort by a column", "", ScopeAnalytical, true},
	{ActionShowInfo, "i", "Show transaction info/details", "Actions", ScopeOverlay, true},
	{ActionEditMerchant, "m", "Edit merchant name (or bulk rename)", "Actions", ScopeAnalytical, false},
	{ActionEditCategory, "c", "Change category (or bulk change)", "Actions", ScopeAnalytical, false},
	{ActionManageCategories, "C", "Manage categories (create, rename, move, merge, delete)", "Actions", ScopeOverlay, false},
	{ActionManageGroups, "G", "Manage category groups (create, rename, merge, delete)", "Actions", ScopeOverlay, false},
	{ActionToggleHidden, "h", "Toggle hide from reports", "Actions", ScopeAnalytical, false},
	{ActionDeleteTransaction, "x", "Delete transaction (with confirmation)", "Actions", ScopeAnalytical, true},
	{ActionToggleSelection, "space", "Toggle selection (for bulk operations)", "Actions", ScopeSelection, true},
	{ActionToggleSelectAll, "ctrl+a", "Select all / Deselect all (toggle)", "Actions", ScopeSelection, true},
	{ActionOpenFilters, "f", "Show filter options", "Filters", ScopeOverlay, true},
	{ActionOpenSearch, "/", "Search transactions", "Filters", ScopeOverlay, true},
	{ActionReviewChanges, "w", "Review and commit pending changes", "System", ScopeOverlay, false},
	{ActionExport, "E", "Export transactions", "System", ScopeOverlay, true},
	{ActionUndo, "u", "Undo most recent pending edit", "System", ScopeAnalytical, false},
	{ActionRedo, "U", "Redo most recent undone edit", "System", ScopeAnalytical, false},
	{ActionRefreshProvider, "r", "Refresh provider data", "System", ScopeAnalytical, false},
	{ActionRefreshProviderHistory, "R", "Refresh complete provider history (Monarch)", "System", ScopeAnalytical, false},
	{ActionOpenHelp, "?", "Show this help screen", "System", ScopeOverlay, true},
	{ActionApplySearch, "", "Apply committed search", "", ScopeAnalytical, true},
	{ActionApplyFilters, "", "Apply staged filters", "", ScopeAnalytical, true},
}

// ReadOnlyActions returns a copy of the ordered action registry.
func ReadOnlyActions() []ActionDefinition {
	return slices.Clone(readOnlyActions)
}

// ActionByID returns one registry entry.
func ActionByID(id ActionID) (ActionDefinition, bool) {
	index := slices.IndexFunc(readOnlyActions, func(definition ActionDefinition) bool {
		return definition.ID == id
	})
	if index < 0 {
		return ActionDefinition{}, false
	}
	return readOnlyActions[index], true
}
