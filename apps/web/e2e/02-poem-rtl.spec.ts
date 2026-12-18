import { readFile } from "node:fs/promises";
import { expect, test } from "@playwright/test";
import { createVerifiedUserSession } from "./helpers/auth";

const URDU_STANZAS = [
	"دلِ ناداں تجھے ہوا کیا ہے",
	"آخر اس درد کی دوا کیا ہے",
	"",
	"ہم ہیں مشتاق اور وہ بیزار",
	"یا الٰہی یہ ماجرا کیا ہے",
].join("\n");

test.describe("RTL Urdu Editor, Prosody, Reader & Share Card (R3)", () => {
	test("write Urdu poem with script detection & live prosody -> publish -> verify RTL reader -> export PNG share card", async ({
		browser,
	}) => {
		const session = await createVerifiedUserSession(browser, "rtl", {
			languages: ["en", "ur"],
			primaryLanguage: "en",
		});

		try {
			const { page, user } = session;
			const poemTitle = `غزلِ امتحان ${user.username}`;

			await page.goto("/write");
			await expect(
				page.getByRole("heading", { name: "Write a poem" }),
			).toBeVisible();

			await page.getByLabel("Title").fill(poemTitle);
			await page.getByLabel("Poem body").fill(URDU_STANZAS);

			// Debounced script detection prompts switching from English to Urdu
			const switchBtn = page.getByRole("button", { name: "Switch to Urdu" });
			await expect(switchBtn).toBeVisible({ timeout: 10_000 });
			await switchBtn.click();

			await expect(page.getByLabel("Primary language")).toHaveValue("ur");
			await expect(page.getByLabel("Poem body")).toHaveAttribute("dir", "rtl");

			// Live prosody preview updates for Urdu
			const liveProsody = page.locator('section[aria-label="Live prosody"]');
			await expect(liveProsody).toContainText("Urdu");
			await expect(liveProsody).toContainText("Radif & Qafia");
			await expect(liveProsody).toContainText("Lines");

			await page.getByRole("button", { name: "Publish poem" }).click();
			await expect(page).toHaveURL(/\/p\/[0-9a-f-]+$/i);

			// Reader assertions
			const article = page.locator("article").first();
			await expect(article).toContainText(poemTitle);
			const poemBody = article.locator('div[lang="ur"][dir="rtl"]');
			await expect(poemBody).toBeVisible();
			await expect(poemBody).toContainText("دلِ ناداں تجھے ہوا کیا ہے");

			const prosodyPanel = page.locator(
				'section[aria-label="Prosody breakdown"]',
			);
			await expect(prosodyPanel).toBeVisible();
			await expect(prosodyPanel).toContainText("Radif & Qafia");

			// Share Card modal + PNG download
			await page.getByRole("button", { name: "Share Card" }).click();
			const dialog = page.getByRole("dialog");
			await expect(dialog).toBeVisible();

			const landscapeBtn = dialog.getByRole("button", {
				name: /Landscape \(1200×630\)/i,
			});
			await landscapeBtn.click();
			await expect(landscapeBtn).toHaveAttribute("aria-pressed", "true");
			await expect(dialog).toContainText("1200 × 630 px");

			const portraitBtn = dialog.getByRole("button", {
				name: /Portrait 4:5 \(1080×1350\)/i,
			});
			await portraitBtn.click();
			await expect(portraitBtn).toHaveAttribute("aria-pressed", "true");
			await expect(dialog).toContainText("1080 × 1350 px");

			const charcoalBtn = dialog.getByRole("button", {
				name: "Charcoal Ink",
			});
			await charcoalBtn.click();
			await expect(charcoalBtn).toHaveAttribute("aria-pressed", "true");

			const parchmentBtn = dialog.getByRole("button", { name: "Parchment" });
			await parchmentBtn.click();
			await expect(parchmentBtn).toHaveAttribute("aria-pressed", "true");

			const [download] = await Promise.all([
				page.waitForEvent("download"),
				dialog.getByRole("button", { name: "Download PNG" }).click(),
			]);

			expect(download.suggestedFilename()).toMatch(/\.png$/i);
			const downloadedPath = await download.path();
			expect(downloadedPath).toBeTruthy();
			if (!downloadedPath) {
				throw new Error("Download path was not created.");
			}
			const bytes = await readFile(downloadedPath);
			expect(bytes.byteLength).toBeGreaterThan(0);
			// PNG magic header: 89 50 4E 47
			expect(bytes[0]).toBe(0x89);
			expect(bytes[1]).toBe(0x50);
			expect(bytes[2]).toBe(0x4e);
			expect(bytes[3]).toBe(0x47);
		} finally {
			await session.context.close();
		}
	});
});
