import createClient, { type ClientOptions } from "openapi-fetch";
import type { components, operations, paths } from "./schema.d.ts";

export type { components, operations, paths };
export type Language = components["schemas"]["LanguageDTO"];
export type ApiErrorEnvelope = components["schemas"]["ErrorResponse"];
export type ApiClient = ReturnType<typeof createApiClient>;

const API_V1_SUFFIX = "/api/v1";

/**
 * Strips trailing slashes and any trailing `/api/v1` prefix so OpenAPI paths
 * such as `/api/v1/languages` never produce a doubled `/api/v1/api/v1/...` URL.
 */
export function normalizeApiBaseUrl(rawUrl?: string): string {
	const trimmed = (rawUrl ?? "").trim().replace(/\/+$/, "");
	if (trimmed.endsWith(API_V1_SUFFIX)) {
		return trimmed.slice(0, -API_V1_SUFFIX.length).replace(/\/+$/, "");
	}
	return trimmed;
}

/**
 * Creates a typed `openapi-fetch` client bound to Qafia's generated OpenAPI `paths`.
 */
export function createApiClient(
	baseUrl?: string,
	options?: Omit<ClientOptions, "baseUrl">,
) {
	return createClient<paths>({
		...options,
		baseUrl: normalizeApiBaseUrl(baseUrl),
	});
}

/**
 * Extracts a safe, human-readable message from a Qafia API error envelope or Error instance.
 */
export function extractApiErrorMessage(
	err: unknown,
	fallback = "Unable to complete request. Please try again.",
): string {
	if (typeof err === "object" && err !== null) {
		if ("error" in err) {
			const inner = (err as { error?: unknown }).error;
			if (
				typeof inner === "object" &&
				inner !== null &&
				"message" in inner &&
				typeof (inner as { message?: unknown }).message === "string"
			) {
				const msg = (inner as { message: string }).message.trim();
				if (msg.length > 0) {
					return msg;
				}
			}
		}
		if (
			err instanceof Error &&
			typeof err.message === "string" &&
			err.message.trim().length > 0 &&
			!err.message.trim().startsWith("{")
		) {
			return err.message.trim();
		}
	}
	return fallback;
}
