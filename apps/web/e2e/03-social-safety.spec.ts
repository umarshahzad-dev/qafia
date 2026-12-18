import { expect, test } from "@playwright/test";
import {
	createVerifiedUserSession,
	publishUrduPoemViaUI,
} from "./helpers/auth";
import { resetLocalAuthRateLimits } from "./helpers/stack";

const URDU_VERSES = [
	"ستاروں سے آگے جہاں اور بھی ہیں",
	"ابھی عشق کے امتحاں اور بھی ہیں",
].join("\n");

test.describe("Social Interactions, Comments, Report & Block (R4)", () => {
	test("like, repost, depth-2 comment, report poem, block and unblock author", async ({
		browser,
	}) => {
		const authorSession = await createVerifiedUserSession(browser, "socau", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});
		const readerSession = await createVerifiedUserSession(browser, "socrd", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});

		try {
			const poemTitle = `آزمائشِ سخن ${authorSession.user.username}`;
			const poemId = await publishUrduPoemViaUI(authorSession.page, {
				title: poemTitle,
				content: URDU_VERSES,
			});

			const readerPage = readerSession.page;
			await readerPage.goto(`/p/${poemId}`);
			await expect(readerPage.getByText(poemTitle)).toBeVisible();

			// Like poem
			const likeBtn = readerPage.getByRole("button", { name: "Like poem" });
			await likeBtn.click();
			const unlikeBtn = readerPage.getByRole("button", { name: "Unlike poem" });
			await expect(unlikeBtn).toBeVisible();
			await expect(unlikeBtn).toContainText("1");

			// Repost poem
			const repostBtn = readerPage.getByRole("button", { name: "Repost poem" });
			await repostBtn.click();
			const removeRepostBtn = readerPage.getByRole("button", {
				name: "Remove repost",
			});
			await expect(removeRepostBtn).toBeVisible();
			await expect(removeRepostBtn).toContainText("1");

			// Top-level comment
			const topCommentText = `Top-level response ${authorSession.user.username}`;
			await readerPage.getByLabel("Add a response").fill(topCommentText);
			await readerPage.getByRole("button", { name: "Post comment" }).click();

			const commentsSection = readerPage.locator("section#comments");
			await expect(commentsSection).toContainText(topCommentText);
			await expect(commentsSection).toContainText("1 comment");

			// Depth-2 reply
			const replyText = `Depth-2 reply ${readerSession.user.username}`;
			await commentsSection
				.getByRole("button", { name: "Reply" })
				.first()
				.click();
			await commentsSection
				.getByPlaceholder(/Write a reply to/i)
				.fill(replyText);
			await commentsSection.getByRole("button", { name: "Post reply" }).click();
			await expect(commentsSection).toContainText(replyText);

			// Report poem
			await readerPage
				.locator("article")
				.first()
				.getByRole("button", { name: "Report" })
				.click();
			const reportDialog = readerPage.getByRole("dialog");
			await expect(
				reportDialog.getByRole("heading", { name: "Report poem" }),
			).toBeVisible();
			await reportDialog.getByLabel("Reason").selectOption("spam");
			await reportDialog
				.getByLabel(/Additional details/i)
				.fill("E2E safety report verification");
			await reportDialog.getByRole("button", { name: "Submit report" }).click();
			await expect(reportDialog).toContainText(
				"Thank you. Your report has been submitted for moderation review.",
			);
			await reportDialog.getByRole("button", { name: "Done" }).click();

			// Block author from profile
			await readerPage.goto(`/u/${authorSession.user.username}`);
			await readerPage.getByRole("button", { name: "Block" }).click();
			const blockDialog = readerPage.getByRole("dialog");
			await blockDialog
				.getByRole("button", { name: `Block @${authorSession.user.username}` })
				.click();
			await expect(readerPage.getByText("Account blocked")).toBeVisible();

			// Reset rate limits before cold-loading blocked routes and settings
			resetLocalAuthRateLimits();

			// Blocked author's poem & profile are inaccessible to reader
			await readerPage.goto(`/p/${poemId}`);
			await expect(
				readerPage.getByRole("heading", { name: "Poem not found" }),
			).toBeVisible();

			await readerPage.goto(`/u/${authorSession.user.username}`);
			await expect(
				readerPage.getByRole("heading", { name: "Poet not found" }),
			).toBeVisible();

			// Unblock via /settings?tab=blocked
			resetLocalAuthRateLimits();
			await readerPage.goto("/settings?tab=blocked");
			await expect(
				readerPage.getByText(`@${authorSession.user.username}`),
			).toBeVisible();
			await readerPage.getByRole("button", { name: "Unblock" }).click();
			await expect(
				readerPage.getByText(`Unblocked @${authorSession.user.username}.`),
			).toBeVisible();

			// Access restored
			await readerPage.goto(`/u/${authorSession.user.username}`);
			await expect(
				readerPage.getByRole("heading", {
					name: authorSession.user.displayName,
				}),
			).toBeVisible();
			await readerPage.goto(`/p/${poemId}`);
			await expect(readerPage.getByText(poemTitle)).toBeVisible();
		} finally {
			await authorSession.context.close();
			await readerSession.context.close();
		}
	});
});
