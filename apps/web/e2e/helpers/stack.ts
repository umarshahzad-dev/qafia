import { execFileSync } from "node:child_process";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HELPERS_DIR = path.dirname(fileURLToPath(import.meta.url));
const REPO_ROOT = path.resolve(HELPERS_DIR, "../../../..");

const ALLOWED_LOCAL_HOSTNAMES = new Set(["localhost", "127.0.0.1"]);

function getEnvVar(name: string): string | undefined {
	const env = (
		globalThis as { process?: { env?: Record<string, string | undefined> } }
	).process?.env;
	return env?.[name];
}

export function getE2EWebUrl(): string {
	return getEnvVar("E2E_WEB_URL") ?? "http://localhost:5173";
}

export function getE2EApiUrl(): string {
	return getEnvVar("E2E_API_URL") ?? "http://localhost:8080/api/v1";
}

export function getE2EMailpitUrl(): string {
	return getEnvVar("E2E_MAILPIT_URL") ?? "http://localhost:8025";
}

export function assertLocalhostTarget(
	rawUrl: string,
	label = "Target URL",
): URL {
	let parsed: URL;
	try {
		parsed = new URL(rawUrl);
	} catch {
		throw new Error(
			`Invalid ${label}: "${rawUrl}". Expected a local HTTP URL.`,
		);
	}
	if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
		throw new Error(
			`Refusing non-HTTP ${label}: "${rawUrl}". Only http/https on localhost or 127.0.0.1 is allowed.`,
		);
	}
	if (!ALLOWED_LOCAL_HOSTNAMES.has(parsed.hostname.toLowerCase())) {
		throw new Error(
			`Refusing to run E2E helpers against non-localhost ${label}: "${rawUrl}". Only localhost or 127.0.0.1 is allowed.`,
		);
	}
	return parsed;
}

function sleep(ms: number): Promise<void> {
	return new Promise((resolve) => setTimeout(resolve, ms));
}

async function checkEndpoint200(url: string): Promise<boolean> {
	try {
		const res = await fetch(url, {
			method: "GET",
			signal: AbortSignal.timeout(3000),
		});
		return res.status === 200;
	} catch {
		return false;
	}
}

export async function waitForStackReady(maxAttempts = 5): Promise<void> {
	const webUrl = assertLocalhostTarget(getE2EWebUrl(), "E2E_WEB_URL");
	const apiUrl = assertLocalhostTarget(getE2EApiUrl(), "E2E_API_URL");
	const mailpitUrl = assertLocalhostTarget(
		getE2EMailpitUrl(),
		"E2E_MAILPIT_URL",
	);

	const readyzUrl = `${apiUrl.origin}/readyz`;
	const webRootUrl = `${webUrl.origin}/`;
	const mailpitMessagesUrl = `${mailpitUrl.origin}/api/v1/messages?limit=1`;

	let lastStatus = { api: false, web: false, mailpit: false };
	for (let attempt = 1; attempt <= maxAttempts; attempt++) {
		const [apiOk, webOk, mailpitOk] = await Promise.all([
			checkEndpoint200(readyzUrl),
			checkEndpoint200(webRootUrl),
			checkEndpoint200(mailpitMessagesUrl),
		]);
		lastStatus = { api: apiOk, web: webOk, mailpit: mailpitOk };
		if (apiOk && webOk && mailpitOk) {
			return;
		}
		if (attempt < maxAttempts) {
			await sleep(1000);
		}
	}

	throw new Error(
		`Local Docker Compose stack is not ready (api /readyz=${String(lastStatus.api)} at ${readyzUrl}, web=${String(lastStatus.web)} at ${webRootUrl}, mailpit=${String(lastStatus.mailpit)} at ${mailpitMessagesUrl}). Run 'make up' first and wait for all services to become healthy.`,
	);
}

export function resetLocalAuthRateLimits(): void {
	assertLocalhostTarget(getE2EWebUrl(), "E2E_WEB_URL");
	assertLocalhostTarget(getE2EApiUrl(), "E2E_API_URL");

	const rawKeys = execFileSync(
		"docker",
		[
			"compose",
			"exec",
			"-T",
			"redis",
			"redis-cli",
			"--scan",
			"--pattern",
			"rl:*",
		],
		{ cwd: REPO_ROOT, encoding: "utf8" },
	);

	const keys = rawKeys
		.split(/\r?\n/)
		.map((line: string) => line.trim())
		.filter((line: string) => line.length > 0);

	for (let i = 0; i < keys.length; i += 100) {
		const batch = keys.slice(i, i + 100);
		execFileSync(
			"docker",
			["compose", "exec", "-T", "redis", "redis-cli", "DEL", ...batch],
			{ cwd: REPO_ROOT, encoding: "utf8" },
		);
	}
}

interface MailpitAddress {
	Address?: string;
}

interface MailpitSummary {
	ID?: string;
	To?: MailpitAddress[];
}

interface MailpitListResponse {
	messages?: MailpitSummary[];
}

interface MailpitDetailResponse {
	HTML?: string;
	Text?: string;
}

export async function fetchMailpitVerificationLink(
	email: string,
	timeoutMs = 20_000,
): Promise<{ token: string; path: string }> {
	const mailpitUrl = assertLocalhostTarget(
		getE2EMailpitUrl(),
		"E2E_MAILPIT_URL",
	);
	const normalizedEmail = email.trim().toLowerCase();
	const deadline = Date.now() + timeoutMs;

	while (Date.now() < deadline) {
		const listRes = await fetch(
			`${mailpitUrl.origin}/api/v1/messages?limit=50`,
			{ signal: AbortSignal.timeout(5000) },
		);
		if (listRes.ok) {
			const payload = (await listRes.json()) as MailpitListResponse;
			const match = (payload.messages ?? []).find((msg) =>
				(msg.To ?? []).some(
					(recipient) =>
						recipient.Address?.trim().toLowerCase() === normalizedEmail,
				),
			);
			if (match?.ID) {
				const detailRes = await fetch(
					`${mailpitUrl.origin}/api/v1/message/${encodeURIComponent(match.ID)}`,
					{ signal: AbortSignal.timeout(5000) },
				);
				if (detailRes.ok) {
					const detail = (await detailRes.json()) as MailpitDetailResponse;
					const body = `${detail.HTML ?? ""}\n${detail.Text ?? ""}`;
					const linkMatch = body.match(
						/\/verify-email\?token=([A-Za-z0-9._~%+-]+)/,
					);
					const rawToken = linkMatch?.[1];
					if (rawToken) {
						return {
							token: decodeURIComponent(rawToken),
							path: `/verify-email?token=${rawToken}`,
						};
					}
				}
			}
		}
		await sleep(400);
	}

	throw new Error(
		`Timed out waiting for Mailpit verification email for ${email}`,
	);
}

export function promoteAdminUser(email: string): void {
	assertLocalhostTarget(getE2EWebUrl(), "E2E_WEB_URL");
	assertLocalhostTarget(getE2EApiUrl(), "E2E_API_URL");

	execFileSync(
		"docker",
		["compose", "exec", "-T", "api", "/app/api", "--promote-admin", email],
		{ cwd: REPO_ROOT, encoding: "utf8" },
	);
}

let uniqueCounter = 0;

export function createUniqueRunSuffix(): string {
	uniqueCounter += 1;
	return `e2e_${Date.now()}_${uniqueCounter}`;
}
