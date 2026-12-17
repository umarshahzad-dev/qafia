import createClient, {
	type ClientOptions,
	type Middleware,
} from "openapi-fetch";
import type { components, operations, paths } from "./schema.d.ts";

export type { components, operations, paths };
export type ApiMiddleware = Middleware;
export type Language = components["schemas"]["LanguageDTO"];
export type PrivateUser = components["schemas"]["PrivateUserDTO"];
export type PublicProfile = components["schemas"]["PublicProfileDTO"];
export type PresignMedia = components["schemas"]["PresignMediaDTO"];
export type ConfirmedMedia = components["schemas"]["ConfirmedMediaDTO"];
export type Session = components["schemas"]["SessionDTO"];
export type Poem = components["schemas"]["PoemDTO"];
export type ProsodyResult = components["schemas"]["Result"];
export type ProsodyMeter = components["schemas"]["Meter"];
export type DetectLanguage = components["schemas"]["DetectLanguageDTO"];
export type CollectionOwner = components["schemas"]["CollectionOwnerDTO"];
export type Collection = components["schemas"]["CollectionDTO"];
export type CollectionDetail = components["schemas"]["CollectionDetailDTO"];
export type CollectionPoemStatus = components["schemas"]["CollectionPoemStatusDTO"];
export type UserSummary = components["schemas"]["UserSummaryDTO"];
export type FollowState = components["schemas"]["FollowStateDTO"];
export type LikeState = components["schemas"]["LikeStateDTO"];
export type RepostState = components["schemas"]["RepostStateDTO"];
export type BlockState = components["schemas"]["BlockStateDTO"];
export type BlockedUser = components["schemas"]["BlockedUserDTO"];
export type CommentUser = components["schemas"]["CommentUserDTO"];
export type Comment = components["schemas"]["CommentDTO"];
export type Report = components["schemas"]["ReportDTO"];
export type FeedActor = components["schemas"]["FeedActorDTO"];
export type FollowingFeedItem = components["schemas"]["FollowingFeedItemDTO"];
export type Trending = components["schemas"]["TrendingDTO"];
export type TrendingHashtag = components["schemas"]["TrendingHashtagDTO"];
export type WriterSummary = components["schemas"]["WriterSummaryDTO"];
export type SearchResult = components["schemas"]["SearchResultDTO"];
export type NotificationActor = components["schemas"]["NotificationActorDTO"];
export type NotificationMetadata =
	components["schemas"]["NotificationMetadataDTO"];
export type Notification = components["schemas"]["NotificationDTO"];
export type MarkNotificationRead =
	components["schemas"]["MarkNotificationReadDTO"];
export type MarkAllNotificationsRead =
	components["schemas"]["MarkAllNotificationsReadDTO"];
export type NotificationPreferences =
	components["schemas"]["NotificationPreferencesDTO"];
export type SSETicket = components["schemas"]["SSETicketDTO"];
export type AIAnalysis = components["schemas"]["PoemAIAnalysisDTO"];
export type PoemAnalysisResponse =
	components["schemas"]["PoemAnalysisResponseDTO"];
export type AIGeneratedDraft = components["schemas"]["GeneratedDraftDTO"];
export type AIJob = components["schemas"]["JobDTO"];
export type AIQuotaWindow = components["schemas"]["QuotaWindowDTO"];
export type AIQuotaSummary = components["schemas"]["QuotaSummaryDTO"];
export interface AIJobCompletedEvent {
	jobId: string;
	jobType: "analysis" | "generate";
	status: "completed" | "failed";
	poemId?: string;
}
export type AdminUserRef = components["schemas"]["UserRefDTO"];
export type AdminReportPoemTarget =
	components["schemas"]["ReportPoemTargetDTO"];
export type AdminReportCommentTarget =
	components["schemas"]["ReportCommentTargetDTO"];
export type AdminReportUserTarget =
	components["schemas"]["ReportUserTargetDTO"];
export type AdminReportTarget = components["schemas"]["ReportTargetDTO"];
export type AdminReport = components["schemas"]["ModerationReportDTO"];
export type AdminPoemVisibility = components["schemas"]["PoemVisibilityDTO"];
export type AdminCommentVisibility =
	components["schemas"]["CommentVisibilityDTO"];
export type AdminUserStatus = components["schemas"]["UserStatusDTO"];
export type AdminAuditLog = components["schemas"]["AuditLogDTO"];
export type Pagination = components["schemas"]["PaginationDTO"];
export type ApiErrorDetail = components["schemas"]["ErrorDetail"];
export type ApiErrorEnvelope = components["schemas"]["ErrorResponse"];
export type ApiClient = ReturnType<typeof createApiClient>;

export interface ParsedApiError {
	code?: string;
	message: string;
	fields?: Record<string, string[]>;
}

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
 * Extracts a safe, structured error detail (code, message, and field validation errors)
 * from a Qafia API error envelope or Error instance without leaking raw JSON/stack traces.
 */
export function extractApiErrorDetail(
	err: unknown,
	fallback = "Unable to complete request. Please try again.",
): ParsedApiError {
	if (typeof err === "object" && err !== null) {
		if ("error" in err) {
			const inner = (err as { error?: unknown }).error;
			if (typeof inner === "object" && inner !== null) {
				const rawCode =
					"code" in inner &&
					typeof (inner as { code?: unknown }).code === "string"
						? (inner as { code: string }).code.trim()
						: "";
				const rawMessage =
					"message" in inner &&
					typeof (inner as { message?: unknown }).message === "string"
						? (inner as { message: string }).message.trim()
						: "";

				let fields: Record<string, string[]> | undefined;
				if ("fields" in inner) {
					const rawFields = (inner as { fields?: unknown }).fields;
					if (typeof rawFields === "object" && rawFields !== null) {
						const parsed: Record<string, string[]> = {};
						for (const [key, value] of Object.entries(rawFields)) {
							if (Array.isArray(value)) {
								const messages = value.filter(
									(item): item is string =>
										typeof item === "string" && item.trim().length > 0,
								);
								if (messages.length > 0) {
									parsed[key] = messages;
								}
							}
						}
						if (Object.keys(parsed).length > 0) {
							fields = parsed;
						}
					}
				}

				return {
					...(rawCode.length > 0 ? { code: rawCode } : {}),
					message: rawMessage.length > 0 ? rawMessage : fallback,
					...(fields ? { fields } : {}),
				};
			}
		}
		if (
			err instanceof Error &&
			typeof err.message === "string" &&
			err.message.trim().length > 0 &&
			!err.message.trim().startsWith("{")
		) {
			return { message: err.message.trim() };
		}
	}
	return { message: fallback };
}

/**
 * Extracts a safe, human-readable message from a Qafia API error envelope or Error instance.
 */
export function extractApiErrorMessage(
	err: unknown,
	fallback = "Unable to complete request. Please try again.",
): string {
	return extractApiErrorDetail(err, fallback).message;
}
