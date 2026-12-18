import { expect, test } from "@playwright/test";
import {
	createVerifiedUserSession,
	publishUrduPoemViaUI,
} from "./helpers/auth";
import { resetLocalAuthRateLimits } from "./helpers/stack";

const URDU_VERSES = [
	"چاندنی رات میں خاموش صدا آتی ہے",
	"دل کے صحرا میں کوئی موجِ ہوا آتی ہے",
].join("\n");

test.describe("Discovery: Home Feeds, Explore & Multilingual Search (R5)", () => {
	test("follow -> Home Following & For You -> /explore/ur + hashtag filter -> /search debounced tabs", async ({
		browser,
	}) => {
		const authorSession = await createVerifiedUserSession(browser, "disau", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});
		const readerSession = await createVerifiedUserSession(browser, "disrd", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});

		try {
			const cleanSuffix = authorSession.user.username.replace(/[^a-z0-9]/g, "");
			const uniqueToken = `qafiadisc${cleanSuffix.slice(-8)}`;
			const uniqueTag = `tag${cleanSuffix.slice(-10)}`;
			const poemTitle = `صدا ${uniqueToken}`;

			const poemId = await publishUrduPoemViaUI(authorSession.page, {
				title: poemTitle,
				content: `${URDU_VERSES}\n${uniqueToken}`,
				hashtags: [uniqueTag],
			});

			const readerPage = readerSession.page;

			// Engage on the poem so it ranks cleanly in For You alongside any seeded dataset
			await readerPage.goto(`/p/${poemId}`);
			await readerPage.getByRole("button", { name: "Like poem" }).click();
			await expect(
				readerPage.getByRole("button", { name: "Unlike poem" }),
			).toBeVisible();
			await readerPage.getByRole("button", { name: "Repost poem" }).click();
			await expect(
				readerPage.getByRole("button", { name: "Remove repost" }),
			).toBeVisible();
			await readerPage
				.getByLabel("Add a response")
				.fill(`Discovery boost ${uniqueToken}`);
			await readerPage.getByRole("button", { name: "Post comment" }).click();
			await expect(readerPage.locator("section#comments")).toContainText(
				`Discovery boost ${uniqueToken}`,
			);

			// Reader follows author
			await readerPage
				.locator("article")
				.first()
				.getByRole("button", {
					name: `Follow @${authorSession.user.username}`,
				})
				.click();
			await expect(
				readerPage
					.locator("article")
					.first()
					.getByRole("button", {
						name: `Unfollow @${authorSession.user.username}`,
					}),
			).toBeVisible();

			// Home -> Following & For You
			resetLocalAuthRateLimits();
			await readerPage
				.locator('nav[aria-label="Primary navigation"]')
				.getByRole("link", { name: "Home" })
				.click();
			await expect(readerPage).toHaveURL(/\/$/);
			await readerPage.locator("#tab-following").click();
			await expect(readerPage.locator("#panel-following")).toContainText(
				poemTitle,
			);

			await readerPage.locator("#tab-for-you").click();
			await readerPage
				.locator("#panel-for-you")
				.getByRole("button", { name: "اردو" })
				.click();
			await expect(readerPage.locator("#panel-for-you")).toContainText(
				poemTitle,
			);

			// /explore/ur -> Recent + hashtag filter narrows results
			resetLocalAuthRateLimits();
			await readerPage.goto("/explore/ur");
			await expect(
				readerPage.getByRole("heading", { name: "Explore Urdu" }),
			).toBeVisible();
			await readerPage.getByRole("button", { name: "Recent" }).click();
			await expect(readerPage.getByRole("main")).toContainText(poemTitle);

			await readerPage
				.getByRole("link", { name: `#${uniqueTag}` })
				.first()
				.click();
			await expect(readerPage).toHaveURL(
				new RegExp(`/explore/ur\\?hashtag=${uniqueTag}`),
			);
			await expect(
				readerPage.getByRole("heading", { name: `Poems tagged #${uniqueTag}` }),
			).toBeVisible();
			await expect(readerPage.getByRole("main")).toContainText(poemTitle);

			// /search with 350ms debounce across All, Poems, Users
			resetLocalAuthRateLimits();
			await readerPage.goto("/search");
			const searchInput = readerPage.locator("#search-page-input");
			await searchInput.fill(uniqueToken);

			// All tab (debounced, no Enter)
			await expect(
				readerPage.getByRole("heading", { name: "Poems", exact: true }),
			).toBeVisible();
			await expect(readerPage.getByRole("main")).toContainText(poemTitle);

			// Poems tab
			await readerPage.getByRole("tab", { name: "Poems" }).click();
			await expect(readerPage.getByRole("main")).toContainText(poemTitle);

			// Users tab searching by author username
			await searchInput.fill(authorSession.user.username);
			await readerPage.getByRole("tab", { name: "Users" }).click();
			await expect(readerPage.getByRole("main")).toContainText(
				`@${authorSession.user.username}`,
			);

			// Switch back to All tab with username query -> returns poet
			await readerPage.getByRole("tab", { name: "All" }).click();
			await expect(readerPage.getByRole("main")).toContainText(
				`@${authorSession.user.username}`,
			);
		} finally {
			await authorSession.context.close();
			await readerSession.context.close();
		}
	});
});
