import { expect, test } from "@playwright/test";
import {
	createTestUserIdentity,
	loginViaUI,
	logoutViaUI,
	registerUserViaUI,
	verifyEmailViaMailpit,
} from "./helpers/auth";
import { resetLocalAuthRateLimits } from "./helpers/stack";

test.describe("Auth, Mailpit Verification & Session Persistence (R2)", () => {
	test.beforeAll(() => {
		resetLocalAuthRateLimits();
	});

	test("register -> unverified banner -> Mailpit verify -> logout -> login -> reload persistence", async ({
		page,
	}) => {
		const user = createTestUserIdentity("auth");

		await registerUserViaUI(page, user, {
			languages: ["en", "ur"],
			primaryLanguage: "en",
		});

		const banner = page.locator(
			'aside[aria-label="Email verification required"]',
		);
		await expect(banner).toBeVisible();
		await expect(banner).toContainText(user.email);

		await verifyEmailViaMailpit(page, user.email);

		await page.getByRole("link", { name: "Continue to Qafia" }).click();
		await expect(page).toHaveURL(/\/$/);
		await expect(banner).toHaveCount(0);

		await logoutViaUI(page);
		await loginViaUI(page, user.email, user.password);
		await expect(page).toHaveURL(/\/$/);
		await expect(
			page.locator("aside").getByText(`@${user.username}`).first(),
		).toBeVisible();

		// Reload verifies cookie-backed /auth/refresh session restoration
		await page.reload();
		await expect(
			page.getByRole("button", { name: "Sign out" }).first(),
		).toBeVisible();
		await expect(
			page.locator("aside").getByText(`@${user.username}`).first(),
		).toBeVisible();
		await expect(banner).toHaveCount(0);
	});
});
