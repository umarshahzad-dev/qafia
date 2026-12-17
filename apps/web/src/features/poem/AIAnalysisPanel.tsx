import {
	type AIAnalysis,
	type Poem,
	extractApiErrorDetail,
} from "@qafia/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { formatPoemDate, withStableKeys } from "../../shared/poetry";
import { useAIJobTracker, useAIQuotaQuery } from "../ai/useAIJobs";
import { FormAlert } from "../auth/AuthPrimitives";

function readFetchError(result: object): unknown {
	if ("error" in result) {
		return result.error;
	}
	return undefined;
}

export interface AIAnalysisPanelProps {
	poem: Poem;
}

export function AIAnalysisPanel({ poem }: AIAnalysisPanelProps) {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { status, user } = useAuth();

	const poemVersionKey = `${poem.id}:${poem.updatedAt}`;
	const [liveEntry, setLiveEntry] = useState<{
		poemKey: string;
		analysis: AIAnalysis;
	} | null>(null);
	const [activeJobId, setActiveJobId] = useState<string | null>(null);
	const [requesting, setRequesting] = useState(false);
	const [errorMessage, setErrorMessage] = useState<string | null>(null);
	const [infoNotice, setInfoNotice] = useState<string | null>(null);

	const { data: aiJobsData } = useAIQuotaQuery(status === "authenticated");

	useAIJobTracker({
		activeJobId,
		onCompleted: (job) => {
			setActiveJobId(null);
			setInfoNotice(null);
			setErrorMessage(null);
			if (job.analysis) {
				setLiveEntry({ poemKey: poemVersionKey, analysis: job.analysis });
				queryClient.setQueryData<Poem>(
					["poem", poem.id, user?.id ?? "guest"],
					(prev) => (prev ? { ...prev, aiAnalysis: job.analysis } : prev),
				);
			}
			void queryClient.invalidateQueries({ queryKey: ["poem", poem.id] });
		},
		onFailed: (message) => {
			setActiveJobId(null);
			setInfoNotice(null);
			setErrorMessage(message);
		},
	});

	const liveAnalysis =
		liveEntry && liveEntry.poemKey === poemVersionKey
			? liveEntry.analysis
			: null;
	const analysis = liveAnalysis ?? poem.aiAnalysis ?? null;
	const isVerified = status === "authenticated" && Boolean(user?.emailVerified);
	const analysisQuota = aiJobsData?.quota?.analysis;
	const themes = withStableKeys(
		Array.isArray(analysis?.themes) ? analysis.themes : [],
	);
	const analyzedDate = formatPoemDate(analysis?.analyzedAt);
	const isQueued = activeJobId !== null;

	async function handleRequestAnalysis() {
		if (!isVerified || requesting || isQueued) {
			return;
		}
		setRequesting(true);
		setErrorMessage(null);
		setInfoNotice(null);
		try {
			const result = await apiClient.POST(
				"/api/v1/poems/{poemId}/ai-analysis",
				{
					params: { path: { poemId: poem.id } },
				},
			);
			const fetchError = readFetchError(result);
			if (fetchError !== undefined) {
				const detail = extractApiErrorDetail(
					fetchError,
					"Unable to start AI literary analysis.",
				);
				if (detail.code === "AI_JOB_IN_PROGRESS") {
					setInfoNotice(
						detail.message ||
							"An AI literary analysis is already running for this poem.",
					);
				} else {
					setErrorMessage(detail.message);
				}
				if (detail.code === "AI_QUOTA_EXCEEDED") {
					void queryClient.invalidateQueries({ queryKey: ["ai-jobs"] });
				}
				return;
			}
			if (result.response && !result.response.ok) {
				setErrorMessage(
					`Unable to start AI literary analysis (HTTP ${result.response.status}).`,
				);
				return;
			}

			const payload = result.data?.data;
			if (!payload) {
				setErrorMessage("AI analysis response was missing.");
				return;
			}

			if (payload.cached && payload.analysis) {
				setLiveEntry({ poemKey: poemVersionKey, analysis: payload.analysis });
				queryClient.setQueryData<Poem>(
					["poem", poem.id, user?.id ?? "guest"],
					(prev) => (prev ? { ...prev, aiAnalysis: payload.analysis } : prev),
				);
				void queryClient.invalidateQueries({ queryKey: ["poem", poem.id] });
				return;
			}

			if (payload.job?.id) {
				setActiveJobId(payload.job.id);
				void queryClient.invalidateQueries({ queryKey: ["ai-jobs"] });
				return;
			}

			if (payload.analysis) {
				setLiveEntry({ poemKey: poemVersionKey, analysis: payload.analysis });
			}
		} catch (err) {
			setErrorMessage(
				extractApiErrorDetail(err, "Unable to start AI literary analysis.")
					.message,
			);
		} finally {
			setRequesting(false);
		}
	}

	return (
		<section
			aria-label="AI literary analysis"
			className="rounded-xl border border-hairline bg-surface p-5"
		>
			<div className="flex flex-wrap items-center justify-between gap-2 border-b border-hairline pb-3">
				<div>
					<h2 className="text-xs font-semibold uppercase tracking-wider text-muted">
						AI literary analysis
					</h2>
					{analysisQuota && (
						<p className="mt-0.5 text-xs text-muted">
							Daily quota: {analysisQuota.remaining} of {analysisQuota.limit}{" "}
							remaining
						</p>
					)}
				</div>

				<div className="flex flex-wrap items-center gap-2">
					{analysis?.isStale && (
						<span className="inline-flex items-center gap-1.5 rounded-full border border-warning/40 bg-subtle px-2.5 py-0.5 text-xs font-medium text-warning">
							<span aria-hidden="true">!</span>
							<span>Outdated — poem edited since analysis</span>
						</span>
					)}
					{isQueued && (
						<span
							aria-live="polite"
							className="rounded-full border border-accent/30 bg-subtle px-2.5 py-0.5 text-xs font-medium text-accent"
						>
							Analyzing...
						</span>
					)}
				</div>
			</div>

			<div className="mt-4 space-y-4">
				{infoNotice && <FormAlert variant="warning">{infoNotice}</FormAlert>}

				{errorMessage && (
					<div
						role="alert"
						className="rounded-lg border border-danger/30 bg-canvas p-4"
					>
						<p className="text-xs font-semibold text-danger">
							AI analysis error
						</p>
						<p className="mt-1 text-xs text-muted">{errorMessage}</p>
						{isVerified && (
							<button
								type="button"
								disabled={requesting || isQueued}
								onClick={() => void handleRequestAnalysis()}
								className="mt-3 inline-flex min-h-11 items-center rounded-lg bg-accent px-3.5 py-1.5 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
							>
								Retry
							</button>
						)}
					</div>
				)}

				{isQueued && (
					<div
						aria-busy="true"
						aria-label="Generating AI literary analysis"
						className="space-y-2.5 rounded-lg border border-hairline bg-canvas p-4"
					>
						<p className="text-xs font-medium text-ink">
							Reading meter, imagery, and poetic structure...
						</p>
						<div className="h-4 w-3/4 animate-pulse rounded bg-subtle" />
						<div className="h-4 w-1/2 animate-pulse rounded bg-subtle" />
					</div>
				)}

				{analysis ? (
					<div className="space-y-4">
						<dl className="grid gap-2.5 sm:grid-cols-2">
							<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
								<dt className="text-[11px] uppercase tracking-wide text-muted">
									Form
								</dt>
								<dd className="bidi-plaintext mt-0.5 text-sm font-semibold text-ink">
									{analysis.form}
								</dd>
							</div>
							<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
								<dt className="text-[11px] uppercase tracking-wide text-muted">
									Style
								</dt>
								<dd className="bidi-plaintext mt-0.5 text-sm font-semibold text-ink">
									{analysis.style}
								</dd>
							</div>
							<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
								<dt className="text-[11px] uppercase tracking-wide text-muted">
									Rhyme scheme
								</dt>
								<dd className="bidi-plaintext mt-0.5 font-mono text-sm font-semibold text-ink">
									{analysis.rhymeScheme}
								</dd>
							</div>
							<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
								<dt className="text-[11px] uppercase tracking-wide text-muted">
									Meter
								</dt>
								<dd className="bidi-plaintext mt-0.5 text-sm font-semibold text-ink">
									{analysis.meter}
								</dd>
							</div>
						</dl>

						<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-2.5">
							<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
								Stanza pattern
							</p>
							<p className="bidi-plaintext mt-1 text-sm text-ink">
								{analysis.stanzaPattern}
							</p>
						</div>

						{themes.length > 0 && (
							<div>
								<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
									Themes
								</p>
								<ul className="mt-2 flex flex-wrap gap-1.5">
									{themes.map((theme) => (
										<li
											key={theme.key}
											className="bidi-plaintext rounded-full border border-hairline bg-subtle px-3 py-0.5 text-xs font-medium text-ink"
										>
											{theme.value}
										</li>
									))}
								</ul>
							</div>
						)}

						<div className="rounded-lg border border-hairline bg-canvas px-3.5 py-3">
							<p className="text-[11px] font-semibold uppercase tracking-wider text-muted">
								Literary insights
							</p>
							<p className="bidi-plaintext mt-1.5 whitespace-pre-wrap text-sm leading-relaxed text-ink">
								{analysis.insights}
							</p>
						</div>

						<div className="flex flex-wrap items-center justify-between gap-3">
							{analyzedDate && (
								<p className="text-xs text-muted">Analyzed on {analyzedDate}</p>
							)}
							{analysis.isStale &&
								(isVerified ? (
									<button
										type="button"
										disabled={requesting || isQueued}
										onClick={() => void handleRequestAnalysis()}
										className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
									>
										{requesting || isQueued ? "Analyzing..." : "Re-analyze"}
									</button>
								) : status === "authenticated" ? (
									<p className="text-xs text-warning">
										Verify your email to re-analyze this edited poem.
									</p>
								) : (
									<p className="text-xs text-muted">
										<Link
											to="/login"
											className="font-semibold text-accent underline underline-offset-4"
										>
											Sign in
										</Link>{" "}
										with a verified account to re-analyze.
									</p>
								))}
						</div>
					</div>
				) : (
					<div className="space-y-3 rounded-lg border border-hairline bg-canvas p-4">
						<p className="text-xs leading-relaxed text-muted">
							Request a structured literary reading covering poetic form, meter,
							themes, and imagery.
						</p>
						{status !== "authenticated" ? (
							<p className="text-xs text-muted">
								<Link
									to="/login"
									className="font-semibold text-accent underline underline-offset-4"
								>
									Sign in
								</Link>{" "}
								to analyze this poem with AI.
							</p>
						) : !isVerified ? (
							<p className="text-xs text-warning">
								Verify your email address before requesting AI literary
								analysis.
							</p>
						) : (
							<button
								type="button"
								disabled={requesting || isQueued}
								onClick={() => void handleRequestAnalysis()}
								className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
							>
								{requesting || isQueued ? "Analyzing..." : "Analyze with AI"}
							</button>
						)}
					</div>
				)}
			</div>
		</section>
	);
}
