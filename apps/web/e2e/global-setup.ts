import {
	assertLocalhostTarget,
	getE2EApiUrl,
	getE2EMailpitUrl,
	getE2EWebUrl,
	resetLocalAuthRateLimits,
	waitForStackReady,
} from "./helpers/stack";

export default async function globalSetup(): Promise<void> {
	assertLocalhostTarget(getE2EWebUrl(), "E2E_WEB_URL");
	assertLocalhostTarget(getE2EApiUrl(), "E2E_API_URL");
	assertLocalhostTarget(getE2EMailpitUrl(), "E2E_MAILPIT_URL");

	await waitForStackReady();
	resetLocalAuthRateLimits();
}
