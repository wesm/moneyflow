package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/wesm/moneyflow/internal/domain"
	"github.com/wesm/moneyflow/internal/home"
	"github.com/wesm/moneyflow/internal/importer/amazon"
	"github.com/wesm/moneyflow/internal/store"
	"github.com/wesm/moneyflow/internal/store/sqlite"
)

// amazonEdits is an Amazon profile with one purchase each of a book and a toy.
type amazonEdits struct {
	t       *testing.T
	profile store.Profile
	service *Service
}

func newAmazonEdits(t *testing.T) *amazonEdits {
	t.Helper()
	return importAmazonEdits(t, amazonOrders(
		t, amazonPurchase{"order-book", "ASIN-BOOK", "Example Book"}, amazonPurchase{"order-toy", "ASIN-TOY", "Example Toy"},
	))
}

// importAmazonEdits is an Amazon profile that holds only what request brings.
func importAmazonEdits(t *testing.T, request AmazonImportRequest) *amazonEdits {
	t.Helper()
	root := t.TempDir()
	profile, err := sqlite.Open(t.Context(), home.Paths{
		Root: root, Database: filepath.Join(root, "moneyflow.db"),
	}, sqlite.DefaultOptions)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, profile.Close()) })
	_, err = ImportAmazonProfile(t.Context(), profile, request)
	require.NoError(t, err)
	service, err := NewProfileService(t.Context(), profile)
	require.NoError(t, err)
	return &amazonEdits{t: t, profile: profile, service: service}
}

type amazonPurchase struct{ order, asin, product string }

func amazonOrders(t *testing.T, purchases ...amazonPurchase) AmazonImportRequest {
	t.Helper()
	candidate := amazon.Candidate{FileCount: 1, LogicalRecordCount: len(purchases)}
	digest := ""
	for index, purchase := range purchases {
		row := amazonIncomingRow(purchase.order, purchase.asin, "", "Order History.csv", index+1)
		row.ProductName = purchase.product
		fingerprints, err := amazon.Fingerprints(row)
		require.NoError(t, err)
		row.IdentityFingerprint, row.FullFingerprint = fingerprints.Identity, fingerprints.Full
		candidate.Rows = append(candidate.Rows, row)
		candidate.ObservedOrderIDs = append(candidate.ObservedOrderIDs, purchase.order)
		digest = row.FullFingerprint
	}
	candidate.Digest = digest
	return AmazonImportRequest{
		Candidate: candidate, Settings: amazon.Settings{Currency: "USD", Scale: 2},
		ImportedAt: time.Date(2026, time.August, 21, 12, 0, 0, 0, time.UTC),
	}
}

func (edits *amazonEdits) stage(product string, action ActionID, input EditInput) {
	edits.t.Helper()
	session := NewSession()
	session.ShowAllDetail()
	_, err := edits.service.Mutate(edits.t.Context(), MutationRequest{
		Action: action, ExpectedRevision: edits.service.Revision(), State: session.ViewState(),
		Selection: EmptySelection(), Input: input,
		Target: &RowTarget{Kind: IdentityTransaction, Identity: string(edits.transaction(product).ID)},
	})
	require.NoError(edits.t, err)
}

func (edits *amazonEdits) commit() {
	edits.t.Helper()
	_, err := edits.service.Commit(edits.t.Context(), CommitRequest{
		ExpectedRevision: edits.service.Revision(), ReviewedRevision: edits.service.Revision(),
	})
	require.NoError(edits.t, err)
}

func (edits *amazonEdits) committed() domain.ProfileSnapshot {
	edits.t.Helper()
	snapshot, err := edits.profile.Load(edits.t.Context())
	require.NoError(edits.t, err)
	return snapshot
}

func (edits *amazonEdits) transaction(product string) domain.TransactionRecord {
	edits.t.Helper()
	for _, transaction := range edits.committed().Committed.Transactions {
		if transaction.Metadata["amazon_product_name"] == product {
			return transaction
		}
	}
	require.Fail(edits.t, "no purchase of "+product)
	return domain.TransactionRecord{}
}

func (edits *amazonEdits) products() []string {
	edits.t.Helper()
	products := []string{}
	for _, transaction := range edits.committed().Committed.Transactions {
		products = append(products, transaction.Metadata["amazon_product_name"])
	}
	return products
}

func TestAmazonImportKeepsCommittedDeletions(t *testing.T) {
	t.Parallel()
	edits := newAmazonEdits(t)
	edits.stage("Example Book", ActionDeleteTransaction, EditInput{})
	edits.commit()

	source, err := edits.profile.LoadAmazonMatchSource(t.Context())
	require.NoError(t, err)
	require.Len(t, source.Items, 1, "a deleted purchase must not match a bank charge")
	assert.Equal(t, "Example Toy", source.Items[0].ProductName)

	// One later import leaves the deleted order out, and the next one includes it.
	_, err = edits.service.ImportAmazon(t.Context(), amazonOrders(t, amazonPurchase{"order-game", "ASIN-GAME", "Example Game"}))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Example Toy", "Example Game"}, edits.products())
	_, err = edits.service.ImportAmazon(t.Context(), amazonOrders(t, amazonPurchase{"order-book", "ASIN-BOOK", "Example Book"}))
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Example Toy", "Example Game"}, edits.products())
}

func TestAmazonImportFilesALaterPurchaseUnderTheMergedMerchant(t *testing.T) {
	t.Parallel()
	edits := newAmazonEdits(t)
	toys := edits.transaction("Example Toy").MerchantID
	edits.stage("Example Book", ActionEditMerchant, EditInput{
		Scope: EditScopeEntity, Label: "Example Toy", DestinationID: toys,
	})
	edits.commit()

	_, err := edits.service.ImportAmazon(t.Context(), amazonOrders(t, amazonPurchase{"order-later", "ASIN-BOOK", "Example Book Reprint"}))

	require.NoError(t, err)
	assert.Equal(t, toys, edits.transaction("Example Book Reprint").MerchantID)
}

func TestAmazonImportWithNothingNewKeepsUndoneEdits(t *testing.T) {
	t.Parallel()
	edits := newAmazonEdits(t)
	edits.stage("Example Book", ActionToggleHidden, EditInput{})
	_, err := edits.service.Undo(t.Context(), edits.service.Revision())
	require.NoError(t, err)
	before := edits.service.Revision()

	result, err := edits.service.ImportAmazon(t.Context(), amazonOrders(
		t, amazonPurchase{"order-book", "ASIN-BOOK", "Example Book"}, amazonPurchase{"order-toy", "ASIN-TOY", "Example Toy"},
	))

	require.NoError(t, err)
	assert.True(t, result.NoOp)
	assert.Equal(t, before, edits.service.Revision())
	_, err = edits.service.Redo(t.Context(), edits.service.Revision())
	assert.NoError(t, err)
}

// A profile without purchases loads its empty lists as nil, which must still count as unchanged.
func TestAmazonImportKeepsUndoneEditsInAProfileWithoutPurchases(t *testing.T) {
	t.Parallel()
	both := amazonOrders(
		t, amazonPurchase{"order-book", "ASIN-BOOK", "Example Book"}, amazonPurchase{"order-toy", "ASIN-TOY", "Example Toy"},
	)
	cancelled := amazonOrders(t)
	cancelled.Candidate.LogicalRecordCount, cancelled.Candidate.CancelledRecordCount = 1, 1
	cancelled.Candidate.ObservedOrderIDs = []string{"order-cancelled"}
	cancelled.Candidate.Digest = both.Candidate.Digest
	for name, test := range map[string]struct {
		request AmazonImportRequest
		deleted []string
	}{
		"every purchase deleted": {both, []string{"Example Book", "Example Toy"}},
		"only cancelled orders":  {cancelled, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			edits := importAmazonEdits(t, test.request)
			for _, product := range test.deleted {
				edits.stage(product, ActionDeleteTransaction, EditInput{})
			}
			if len(test.deleted) > 0 {
				edits.commit()
			}
			_, err := edits.service.Mutate(t.Context(), MutationRequest{
				Action: ActionManageGroups, ExpectedRevision: edits.service.Revision(),
				State: DefaultViewState(), Selection: EmptySelection(),
				Input: EditInput{Taxonomy: TaxonomyCreate, EntityID: "group_example", Label: "Example Group"},
			})
			require.NoError(t, err)
			_, err = edits.service.Undo(t.Context(), edits.service.Revision())
			require.NoError(t, err)
			before := edits.service.Revision()

			result, err := edits.service.ImportAmazon(t.Context(), test.request)

			require.NoError(t, err)
			assert.True(t, result.NoOp)
			assert.Equal(t, before, edits.service.Revision())
			_, err = edits.service.Redo(t.Context(), edits.service.Revision())
			assert.NoError(t, err)
		})
	}
}

// Amazon can stop reporting a purchase and report it again later. That must not undo the user's
// deletion, but a purchase only Amazon dropped comes back.
func TestAmazonImportKeepsADeletionThroughAPurchaseAmazonDrops(t *testing.T) {
	t.Parallel()
	for name, dropped := range map[string]func(*testing.T) AmazonImportRequest{
		"missing from its order": func(t *testing.T) AmazonImportRequest {
			return amazonOrders(t, amazonPurchase{"order-set", "ASIN-PEN", "Example Pen"})
		},
		"order cancelled": func(t *testing.T) AmazonImportRequest {
			request := amazonOrders(t, amazonPurchase{"order-other", "ASIN-GAME", "Example Game"})
			request.Candidate.ObservedOrderIDs = append(request.Candidate.ObservedOrderIDs, "order-set")
			return request
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			edits := newAmazonEdits(t)
			set := amazonOrders(
				t, amazonPurchase{"order-set", "ASIN-PEN", "Example Pen"}, amazonPurchase{"order-set", "ASIN-INK", "Example Ink"},
			)
			set.Candidate.ObservedOrderIDs = []string{"order-set"}
			_, err := edits.service.ImportAmazon(t.Context(), set)
			require.NoError(t, err)
			edits.stage("Example Ink", ActionDeleteTransaction, EditInput{})
			edits.commit()

			_, err = edits.service.ImportAmazon(t.Context(), dropped(t))
			require.NoError(t, err)
			_, err = edits.service.ImportAmazon(t.Context(), set)
			require.NoError(t, err)

			assert.Contains(t, edits.products(), "Example Pen")
			assert.NotContains(t, edits.products(), "Example Ink")
			source, err := edits.profile.LoadAmazonMatchSource(t.Context())
			require.NoError(t, err)
			for _, item := range source.Items {
				assert.NotEqual(t, "Example Ink", item.ProductName)
			}
		})
	}
}
