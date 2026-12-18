import { expect, test } from "@playwright/test";
import {
	createVerifiedUserSession,
	loginViaUI,
	logoutViaUI,
	publishUrduPoemViaUI,
} from "./helpers/auth";
import { promoteAdminUser, resetLocalAuthRateLimits } from "./helpers/stack";

const URDU_VERSES = [
	"آئینہ دیکھ کر حیران ہوا جاتا ہوں",
	"اپنے ہی عکس سے انجان ہوا جاتا ہوں",
].join("\n");

test.describe("Admin Report Moderation & RBAC (R7)", () => {
	test("non-admin denied -> promote admin -> resolve report & hide poem -> public 404 & audit log", async ({
		browser,
	}) => {
		const authorSession = await createVerifiedUserSession(browser, "admau", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});
		const readerSession = await createVerifiedUserSession(browser, "admrd", {
			languages: ["ur", "en"],
			primaryLanguage: "ur",
		});
		const adminSession = await createVerifiedUserSession(browser, "admop", {
			languages: ["en"],
			primaryLanguage: "en",
		});

		try {
			const poemTitle = `رپورٹِ سخن ${authorSession.user.username}`;
			const poemId = await publishUrduPoemViaUI(authorSession.page, {
				title: poemTitle,
				content: URDU_VERSES,
			});

			// Reader submits a report on the poem
			const reportDetail = `E2E moderation case ${authorSession.user.username}`;
			await readerSession.page.goto(`/p/${poemId}`);
			await readerSession.page
				.locator("article")
				.first()
				.getByRole("button", { name: "Report" })
				.click();
			const reportDialog = readerSession.page.getByRole("dialog");
			await reportDialog.getByLabel("Reason").selectOption("harassment");
			await reportDialog.getByLabel(/Additional details/i).fill(reportDetail);
			await reportDialog.getByRole("button", { name: "Submit report" }).click();
			await expect(reportDialog).toContainText(
				"Thank you. Your report has been submitted for moderation review.",
			);
			await reportDialog.getByRole("button", { name: "Done" }).click();

			// Non-admin user is denied on /admin/reports and does not see Admin nav link
			const adminPage = adminSession.page;
			const primaryNav = adminPage.locator(
				'nav[aria-label="Primary navigation"]',
			);
			await expect(primaryNav.getByRole("link", { name: "Admin" })).toHaveCount(
				0,
			);

			await adminPage.goto("/admin/reports");
			await expect(
				adminPage.getByRole("heading", { name: "403 Access Denied" }),
			).toBeVisible();

			// Promote user via guarded localhost helper, re-login to refresh JWT role claim
			promoteAdminUser(adminSession.user.email);
			resetLocalAuthRateLimits();
			await logoutViaUI(adminPage);
			await loginViaUI(
				adminPage,
				adminSession.user.email,
				adminSession.user.password,
			);

			const adminNavLink = primaryNav.getByRole("link", { name: "Admin" });
			await expect(adminNavLink).toBeVisible();
			await adminNavLink.click();
			await expect(adminPage).toHaveURL(/\/admin\/reports$/);

			// Locate the open report card for our poem
			const openCard = adminPage
				.locator("article")
				.filter({ hasText: reportDetail })
				.first();
			await expect(openCard).toBeVisible();
			await expect(openCard).toContainText(poemTitle);

			// Resolve with required reason
			const resolveReason = `Resolved policy report ${authorSession.user.username}`;
			await openCard.getByRole("button", { name: "Resolve" }).click();
			const actionDialog = adminPage.getByRole("dialog");
			await expect(
				actionDialog.getByRole("heading", { name: "Resolve Report" }),
			).toBeVisible();

			// Verify required reason validation when blank
			await actionDialog
				.getByRole("button", { name: "Confirm Resolve" })
				.click();
			await expect(actionDialog).toContainText("Enter a moderation reason");

			await actionDialog.getByLabel("Moderation reason").fill(resolveReason);
			await actionDialog
				.getByRole("button", { name: "Confirm Resolve" })
				.click();
			await expect(adminPage.getByRole("main")).toContainText(
				"Report marked as resolved.",
			);

			// Switch to Resolved tab and hide the reported poem
			await adminPage.getByRole("tab", { name: "Resolved" }).click();
			const resolvedCard = adminPage
				.locator("article")
				.filter({ hasText: reportDetail })
				.first();
			await expect(resolvedCard).toBeVisible();

			const hideReason = `Hidden poem after resolution ${authorSession.user.username}`;
			await resolvedCard.getByRole("button", { name: "Hide Poem" }).click();
			const hideDialog = adminPage.getByRole("dialog");
			await expect(
				hideDialog.getByRole("heading", { name: "Hide Poem" }),
			).toBeVisible();
			await hideDialog.getByLabel("Moderation reason").fill(hideReason);
			await hideDialog.getByRole("button", { name: "Hide Poem" }).click();
			await expect(adminPage.getByRole("main")).toContainText(
				"Poem hidden from public discovery and reader views.",
			);

			// Public reader sees poem as unavailable / 404
			resetLocalAuthRateLimits();
			await readerSession.page.goto(`/p/${poemId}`);
			await expect(
				readerSession.page.getByRole("heading", { name: "Poem not found" }),
			).toBeVisible();

			// Immutable audit log table shows both entries
			await adminPage.getByRole("tab", { name: "Audit Log" }).click();
			const auditTable = adminPage.locator("table");
			await expect(auditTable).toContainText(resolveReason);
			await expect(auditTable).toContainText(hideReason);
		} finally {
			await authorSession.context.close();
			await readerSession.context.close();
			await adminSession.context.close();
		}
	});
});
