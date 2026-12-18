import { expect, test } from "@playwright/test";
import {
	createVerifiedUserSession,
	publishUrduPoemViaUI,
} from "./helpers/auth";

const URDU_VERSES = [
	"وقت کی لہر میں ایک نام ابھرتا ہے",
	"شام کے سائے میں اک چراغ سا جلتا ہے",
].join("\n");

test.describe("Live SSE Notifications (R6)", () => {
	test("live unread badge updates on Context A without reload -> /notifications -> mark read clears badge", async ({
		browser,
	}) => {
		const authorSession = await createVerifiedUserSession(browser, "sseau", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});
		const readerSession = await createVerifiedUserSession(browser, "sserd", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});

		try {
			const poemTitle = `پیغامِ سحر ${authorSession.user.username}`;
			const poemId = await publishUrduPoemViaUI(authorSession.page, {
				title: poemTitle,
				content: URDU_VERSES,
			});

			const authorPage = authorSession.page;
			const sseStreamPromise = authorPage.waitForResponse(
				(res) =>
					res.url().includes("/api/v1/events/stream") && res.status() === 200,
			);
			await authorPage.goto("/");
			await sseStreamPromise;

			// Confirm zero unread badge initially
			const primaryNav = authorPage.locator(
				'nav[aria-label="Primary navigation"]',
			);
			const notifNavLink = primaryNav.locator('a[href="/notifications"]');
			await expect(notifNavLink).toHaveAttribute("aria-label", "Notifications");

			// Context B likes and comments on author's poem
			const readerPage = readerSession.page;
			await readerPage.goto(`/p/${poemId}`);
			await readerPage.getByRole("button", { name: "Like poem" }).click();
			await expect(
				readerPage.getByRole("button", { name: "Unlike poem" }),
			).toBeVisible();

			await readerPage
				.getByLabel("Add a response")
				.fill(`Live SSE comment ${readerSession.user.username}`);
			await readerPage.getByRole("button", { name: "Post comment" }).click();
			await expect(readerPage.locator("section#comments")).toContainText(
				`Live SSE comment ${readerSession.user.username}`,
			);

			// Context A updates unread badge in real time without page reload
			await expect(notifNavLink).toHaveAttribute(
				"aria-label",
				/Notifications \(\d+ unread\)/,
				{ timeout: 15_000 },
			);

			// Navigate to /notifications and mark all read
			await notifNavLink.click();
			await expect(authorPage).toHaveURL(/\/notifications$/);
			await expect(authorPage.getByRole("main")).toContainText(
				"liked your poem",
			);
			await expect(authorPage.getByRole("main")).toContainText(
				"commented on your poem",
			);

			await authorPage.getByRole("button", { name: "Mark all read" }).click();
			await expect(notifNavLink).toHaveAttribute("aria-label", "Notifications");
		} finally {
			await authorSession.context.close();
			await readerSession.context.close();
		}
	});
});
