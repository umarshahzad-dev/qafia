import {
	type Browser,
	type BrowserContext,
	type Page,
	expect,
} from "@playwright/test";
import {
	createUniqueRunSuffix,
	fetchMailpitVerificationLink,
	resetLocalAuthRateLimits,
} from "./stack";

export interface TestUserIdentity {
	email: string;
	username: string;
	displayName: string;
	password: string;
}

export function createTestUserIdentity(prefix = "poet"): TestUserIdentity {
	const suffix = createUniqueRunSuffix();
	const cleanPrefix = prefix
		.toLowerCase()
		.replace(/[^a-z0-9]/g, "")
		.slice(0, 6);
	const username = `${cleanPrefix || "poet"}_${suffix}`.slice(0, 30);
	return {
		email: `${username}@example.com`,
		username,
		displayName: `Test ${cleanPrefix || "Poet"} ${suffix.split("_").pop() ?? "1"}`,
		password: "QafiaE2ePassword!2026",
	};
}

export async function registerUserViaUI(
	page: Page,
	identity: TestUserIdentity,
	options?: {
		languages?: string[];
		primaryLanguage?: string;
	},
): Promise<void> {
	await page.goto("/register");
	await expect(
		page.getByRole("heading", { name: "Create your poet account" }),
	).toBeVisible();

	await page.getByLabel("Email").fill(identity.email);
	await page.getByLabel("Username").fill(identity.username);
	await page.getByLabel("Display name").fill(identity.displayName);
	await page.getByLabel("Password").fill(identity.password);

	// Wait for the languages query to populate and auto-select default "en"
	const englishCheckbox = page.getByRole("checkbox", { name: /English/i });
	await expect(englishCheckbox).toBeVisible();
	await expect(englishCheckbox).toBeChecked();

	const desiredLanguages = options?.languages ?? ["en"];
	const languageNames: Record<string, RegExp> = {
		en: /English/i,
		ur: /Urdu/i,
		tr: /Turkish/i,
		bn: /Bengali/i,
		ar: /Arabic/i,
	};

	for (const code of desiredLanguages) {
		const pattern = languageNames[code];
		if (!pattern) {
			continue;
		}
		const cb = page.getByRole("checkbox", { name: pattern });
		if (!(await cb.isChecked())) {
			await cb.check();
		}
	}

	if (!desiredLanguages.includes("en") && (await englishCheckbox.isChecked())) {
		await englishCheckbox.uncheck();
	}

	const primaryLanguage =
		options?.primaryLanguage ?? desiredLanguages[0] ?? "en";
	await page.getByLabel("Primary language").selectOption(primaryLanguage);

	await page
		.getByRole("checkbox", { name: /I confirm I am at least 13 years old\./i })
		.check();
	await page
		.getByRole("checkbox", {
			name: /I accept the Terms of Service and Privacy Policy\./i,
		})
		.check();

	await page.getByRole("button", { name: "Create account" }).click();
	await expect(page).toHaveURL(/\/$/);
	await expect(
		page.locator('aside[aria-label="Email verification required"]'),
	).toBeVisible();
}

export async function verifyEmailViaMailpit(
	page: Page,
	email: string,
): Promise<void> {
	const link = await fetchMailpitVerificationLink(email);
	await page.goto(link.path);
	await expect(
		page.getByText("Your email address has been verified."),
	).toBeVisible();
}

export async function loginViaUI(
	page: Page,
	email: string,
	password: string,
): Promise<void> {
	await page.goto("/login");
	await expect(
		page.getByRole("heading", { name: "Sign in to Qafia" }),
	).toBeVisible();

	await page.getByLabel("Email").fill(email);
	await page.getByLabel("Password").fill(password);
	await page.getByRole("button", { name: "Sign in" }).click();

	await expect(
		page.getByRole("button", { name: "Sign out" }).first(),
	).toBeVisible();
}

export async function logoutViaUI(page: Page): Promise<void> {
	await page.getByRole("button", { name: "Sign out" }).first().click();
	await expect(
		page.getByRole("link", { name: "Sign in" }).first(),
	).toBeVisible();
}

export interface AuthenticatedContextSession {
	context: BrowserContext;
	page: Page;
	user: TestUserIdentity;
}

export async function createVerifiedUserSession(
	browser: Browser,
	prefix: string,
	options?: {
		languages?: string[];
		primaryLanguage?: string;
	},
): Promise<AuthenticatedContextSession> {
	resetLocalAuthRateLimits();
	const user = createTestUserIdentity(prefix);
	const context = await browser.newContext();
	const page = await context.newPage();

	await registerUserViaUI(page, user, options);
	await verifyEmailViaMailpit(page, user.email);
	await page.getByRole("link", { name: "Continue to Qafia" }).click();
	await expect(page).toHaveURL(/\/$/);
	await expect(
		page.locator('aside[aria-label="Email verification required"]'),
	).toHaveCount(0);

	return { context, page, user };
}

export async function publishUrduPoemViaUI(
	page: Page,
	poem: {
		title: string;
		content: string;
		hashtags?: string[];
	},
): Promise<string> {
	await page
		.locator('nav[aria-label="Primary navigation"]')
		.getByRole("link", { name: "Write" })
		.click();
	await expect(page).toHaveURL(/\/write$/);
	await expect(
		page.getByRole("heading", { name: "Write a poem" }),
	).toBeVisible();

	await page.getByLabel("Primary language").selectOption("ur");
	await page.getByLabel("Title").fill(poem.title);
	await page.getByLabel("Poem body").fill(poem.content);

	for (const tag of poem.hashtags ?? []) {
		const tagInput = page.getByLabel(/Hashtags/i);
		await tagInput.fill(tag);
		await page.getByRole("button", { name: "Add tag" }).click();
	}

	await page.getByRole("button", { name: "Publish poem" }).click();
	await expect(page).toHaveURL(/\/p\/[0-9a-f-]+$/i);
	const match = page.url().match(/\/p\/([0-9a-f-]+)$/i);
	if (!match?.[1]) {
		throw new Error(`Expected poem ID in URL, got ${page.url()}`);
	}
	return match[1];
}
