package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/playwright-community/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EAuth_CrossUserIsolation(t *testing.T) {
	t.Run("UserBCannotSeeUserAItem", func(t *testing.T) {
		pageA := setupTestWithLogin(t)
		gotoAndWait(t, pageA, fmt.Sprintf("%s/wardrobe", webappURL))

		itemName := fmt.Sprintf("Secret Jacket %d", time.Now().Unix())
		_, err := dbTest.Exec(`
			INSERT INTO items (id, user_id, name, category, created_at, updated_at)
			SELECT gen_random_uuid(), id, $1, 'Outerwear', now(), now()
			FROM users
			ORDER BY created_at DESC
			LIMIT 1
		`, itemName)
		require.NoError(t, err)

		// Reload so user A sees their item
		gotoAndWait(t, pageA, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, expect.Locator(pageA.Locator("body")).ToContainText(itemName))

		// Get the item URL from user A's page
		itemLink := pageA.Locator(fmt.Sprintf("a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)
		itemURL := webappURL + href

		// User B logs in with a new isolated browser context
		pageB := setupSecondUser(t)
		gotoAndWait(t, pageB, fmt.Sprintf("%s/wardrobe", webappURL))

		// User B should NOT see user A's item in their wardrobe
		require.NoError(t, expect.Locator(pageB.Locator("body")).Not().ToContainText(itemName))

		// User B navigates directly to user A's item URL — should get not-found/empty
		_, _ = pageB.Goto(itemURL, playwright.PageGotoOptions{
			WaitUntil: playwright.WaitUntilStateDomcontentloaded,
		})
		waitForAlpine(t, pageB)

		require.NoError(t, expect.Locator(pageB.Locator("body")).Not().ToContainText(itemName))
	})

	t.Run("UserASeesOnlyOwnItems", func(t *testing.T) {
		pageA := setupTestWithLogin(t)

		itemNameA := fmt.Sprintf("Alice Dress %d", time.Now().Unix())
		_, err := dbTest.Exec(`
			INSERT INTO items (id, user_id, name, category, created_at, updated_at)
			SELECT gen_random_uuid(), id, $1, 'Dresses', now(), now()
			FROM users
			ORDER BY created_at DESC
			LIMIT 1
		`, itemNameA)
		require.NoError(t, err)

		// User B logs in — creates a second user row in DB
		pageB := setupSecondUser(t)

		itemNameB := fmt.Sprintf("Bob Shoes %d", time.Now().Unix())
		_, err = dbTest.Exec(`
			INSERT INTO items (id, user_id, name, category, created_at, updated_at)
			SELECT gen_random_uuid(), id, $1, 'Shoes', now(), now()
			FROM users
			ORDER BY created_at DESC
			LIMIT 1
		`, itemNameB)
		require.NoError(t, err)

		// User A should see their item but not user B's
		gotoAndWait(t, pageA, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, expect.Locator(pageA.Locator("body")).ToContainText(itemNameA))
		require.NoError(t, expect.Locator(pageA.Locator("body")).Not().ToContainText(itemNameB))

		// User B should see their item but not user A's
		gotoAndWait(t, pageB, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, expect.Locator(pageB.Locator("body")).ToContainText(itemNameB))
		require.NoError(t, expect.Locator(pageB.Locator("body")).Not().ToContainText(itemNameA))
	})
}
