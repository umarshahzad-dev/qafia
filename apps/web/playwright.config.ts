import { defineConfig, devices } from "@playwright/test";

const nodeEnv =
	(globalThis as { process?: { env?: Record<string, string | undefined> } })
		.process?.env ?? {};
const webBaseUrl = nodeEnv.E2E_WEB_URL ?? "http://localhost:5173";

export default defineConfig({
	testDir: "./e2e",
	fullyParallel: false,
	workers: 1,
	retries: 0,
	timeout: 60_000,
	expect: {
		timeout: 15_000,
	},
	globalSetup: "./e2e/global-setup.ts",
	use: {
		baseURL: webBaseUrl,
		trace: "retain-on-failure",
		screenshot: "only-on-failure",
		acceptDownloads: true,
	},
	projects: [
		{
			name: "chromium",
			use: {
				...devices["Desktop Chrome"],
				viewport: { width: 1280, height: 800 },
			},
		},
	],
});
