import {
	type AIJob,
	type AIQuotaSummary,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef } from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { useSSE } from "../../app/sse";

export interface AIJobsListData {
	jobs: AIJob[];
	quota: AIQuotaSummary | null;
}

export function useAIQuotaQuery(enabled = true) {
	const apiClient = useApiClient();
	const { status, user } = useAuth();

	return useQuery<AIJobsListData, unknown>({
		queryKey: ["ai-jobs", user?.id ?? "guest"],
		enabled:
			enabled &&
			status === "authenticated" &&
			Boolean(user?.id) &&
			typeof apiClient.GET === "function",
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/ai/jobs", {
				params: { query: { limit: 5 } },
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load AI quota (HTTP ${result.response.status}).`,
				);
			}
			return {
				jobs: Array.isArray(result.data?.data) ? result.data.data : [],
				quota: result.data?.quota ?? null,
			};
		},
	});
}

export interface UseAIJobTrackerOptions {
	activeJobId: string | null;
	onCompleted: (job: AIJob) => void;
	onFailed: (message: string, job?: AIJob) => void;
}

const POLL_INTERVAL_MS = 3000;

export function useAIJobTracker({
	activeJobId,
	onCompleted,
	onFailed,
}: UseAIJobTrackerOptions) {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { connectionStatus, subscribeAIJobCompleted } = useSSE();

	const onCompletedRef = useRef(onCompleted);
	onCompletedRef.current = onCompleted;
	const onFailedRef = useRef(onFailed);
	onFailedRef.current = onFailed;
	const inFlightJobRef = useRef<string | null>(null);

	const checkJob = useCallback(
		async (jobId: string) => {
			if (
				inFlightJobRef.current === jobId ||
				typeof apiClient.GET !== "function"
			) {
				return;
			}
			inFlightJobRef.current = jobId;
			try {
				const result = await apiClient.GET("/api/v1/ai/jobs/{jobId}", {
					params: { path: { jobId } },
				});
				if (result.error !== undefined) {
					onFailedRef.current(
						extractApiErrorMessage(
							result.error,
							"Unable to check AI job status.",
						),
					);
					return;
				}
				if (result.response && !result.response.ok) {
					onFailedRef.current(
						`Unable to check AI job status (HTTP ${result.response.status}).`,
					);
					return;
				}
				const job = result.data?.data;
				if (!job) {
					return;
				}
				if (job.status === "completed") {
					void queryClient.invalidateQueries({ queryKey: ["ai-jobs"] });
					if (job.poemId) {
						void queryClient.invalidateQueries({
							queryKey: ["poem", job.poemId],
						});
					}
					onCompletedRef.current(job);
				} else if (job.status === "failed") {
					void queryClient.invalidateQueries({ queryKey: ["ai-jobs"] });
					onFailedRef.current(
						job.errorMessage || "AI processing failed. Please try again.",
						job,
					);
				}
			} catch (err) {
				onFailedRef.current(
					extractApiErrorMessage(err, "Unable to check AI job status."),
				);
			} finally {
				if (inFlightJobRef.current === jobId) {
					inFlightJobRef.current = null;
				}
			}
		},
		[apiClient, queryClient],
	);

	useEffect(() => {
		if (!activeJobId) {
			return;
		}
		return subscribeAIJobCompleted((event) => {
			if (event.jobId === activeJobId) {
				void checkJob(activeJobId);
			}
		});
	}, [activeJobId, subscribeAIJobCompleted, checkJob]);

	useEffect(() => {
		if (!activeJobId || connectionStatus === "connected") {
			return;
		}
		const timer = window.setInterval(() => {
			void checkJob(activeJobId);
		}, POLL_INTERVAL_MS);
		return () => {
			window.clearInterval(timer);
		};
	}, [activeJobId, connectionStatus, checkJob]);
}
