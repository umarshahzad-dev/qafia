import {
	type AIGeneratedDraft,
	type Language,
	extractApiErrorDetail,
} from "@qafia/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useEffect, useId, useState } from "react";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	DEFAULT_LANGUAGE_NAMES,
	SUPPORTED_POEM_LANGUAGES,
	poemDirection,
	poemFontClass,
	poemTitleFontClass,
} from "../../shared/poetry";
import { useAIJobTracker, useAIQuotaQuery } from "../ai/useAIJobs";
import { FieldError, FormAlert, INPUT_CLASS } from "../auth/AuthPrimitives";

type DraftLength = "short" | "medium" | "long";

const MIN_TOPIC_CHARS = 3;
const MAX_TOPIC_CHARS = 300;
const MAX_STYLE_MOOD_CHARS = 60;

export interface AIDraftDrawerProps {
	open: boolean;
	onClose: () => void;
	currentLanguage: string;
	availableLanguages: readonly Language[];
	hasUnsavedContent: boolean;
	onInsertDraft: (draft: AIGeneratedDraft) => void;
}

export function AIDraftDrawer({
	open,
	onClose,
	currentLanguage,
	availableLanguages,
	hasUnsavedContent,
	onInsertDraft,
}: AIDraftDrawerProps) {
	const apiClient = useApiClient();
	const queryClient = useQueryClient();
	const { user } = useAuth();

	const titleId = useId();
	const topicId = useId();
	const topicErrId = useId();
	const languageId = useId();
	const styleId = useId();
	const moodId = useId();
	const lengthId = useId();

	const [topic, setTopic] = useState("");
	const [language, setLanguage] = useState(currentLanguage);
	const [style, setStyle] = useState("");
	const [mood, setMood] = useState("");
	const [length, setLength] = useState<DraftLength>("medium");

	const [submitting, setSubmitting] = useState(false);
	const [activeJobId, setActiveJobId] = useState<string | null>(null);
	const [generatedDraft, setGeneratedDraft] = useState<AIGeneratedDraft | null>(
		null,
	);
	const [confirmOverwrite, setConfirmOverwrite] = useState(false);
	const [topicError, setTopicError] = useState<string | undefined>(undefined);
	const [errorMessage, setErrorMessage] = useState<string | null>(null);
	const [infoNotice, setInfoNotice] = useState<string | null>(null);

	const isVerified = Boolean(user?.emailVerified);
	const { data: aiJobsData } = useAIQuotaQuery(open);
	const generateQuota = aiJobsData?.quota?.generate;

	useEffect(() => {
		if (open && !activeJobId && !generatedDraft) {
			const normalized = currentLanguage.trim().toLowerCase();
			setLanguage(
				(SUPPORTED_POEM_LANGUAGES as readonly string[]).includes(normalized)
					? normalized
					: "en",
			);
		}
	}, [open, currentLanguage, activeJobId, generatedDraft]);

	useEffect(() => {
		if (!open) {
			return;
		}
		function handleKeyDown(event: KeyboardEvent) {
			if (event.key === "Escape") {
				onClose();
			}
		}
		window.addEventListener("keydown", handleKeyDown);
		return () => window.removeEventListener("keydown", handleKeyDown);
	}, [open, onClose]);

	useAIJobTracker({
		activeJobId,
		onCompleted: (job) => {
			setActiveJobId(null);
			setInfoNotice(null);
			setErrorMessage(null);
			if (job.draft) {
				setGeneratedDraft(job.draft);
				setConfirmOverwrite(false);
			} else {
				setErrorMessage("Completed AI job did not include a poem draft.");
			}
		},
		onFailed: (message) => {
			setActiveJobId(null);
			setInfoNotice(null);
			setErrorMessage(message);
		},
	});

	if (!open) {
		return null;
	}

	const languageOptions =
		availableLanguages.length > 0
			? availableLanguages
			: SUPPORTED_POEM_LANGUAGES.map((code) => ({
					code,
					name: DEFAULT_LANGUAGE_NAMES[code] ?? code.toUpperCase(),
					nativeName: DEFAULT_LANGUAGE_NAMES[code] ?? code.toUpperCase(),
					direction: poemDirection(code),
				}));

	const isWorking = submitting || activeJobId !== null;
	const topicCharCount = Array.from(topic.trim()).length;

	async function submitGeneration() {
		if (!isVerified || isWorking) {
			return;
		}
		const trimmedTopic = topic.trim();
		const len = Array.from(trimmedTopic).length;
		if (len < MIN_TOPIC_CHARS || len > MAX_TOPIC_CHARS) {
			setTopicError("Topic must be between 3 and 300 characters.");
			return;
		}
		setTopicError(undefined);
		setSubmitting(true);
		setErrorMessage(null);
		setInfoNotice(null);
		setConfirmOverwrite(false);

		const trimmedStyle = style.trim().slice(0, MAX_STYLE_MOOD_CHARS);
		const trimmedMood = mood.trim().slice(0, MAX_STYLE_MOOD_CHARS);

		try {
			const result = await apiClient.POST("/api/v1/ai/generate", {
				body: {
					topic: trimmedTopic,
					language,
					length,
					...(trimmedStyle ? { style: trimmedStyle } : {}),
					...(trimmedMood ? { mood: trimmedMood } : {}),
				},
			});
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(
					result.error,
					"Unable to generate poem draft.",
				);
				if (detail.fields?.topic?.[0]) {
					setTopicError(detail.fields.topic[0]);
				}
				if (detail.code === "AI_JOB_IN_PROGRESS") {
					setInfoNotice(
						detail.message || "An AI draft generation job is already running.",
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
					`Unable to generate poem draft (HTTP ${result.response.status}).`,
				);
				return;
			}
			const job = result.data?.data;
			if (!job) {
				setErrorMessage("AI job response was missing.");
				return;
			}
			if (job.status === "completed" && job.draft) {
				setGeneratedDraft(job.draft);
				return;
			}
			setActiveJobId(job.id);
			void queryClient.invalidateQueries({ queryKey: ["ai-jobs"] });
		} catch (err) {
			setErrorMessage(
				extractApiErrorDetail(err, "Unable to generate poem draft.").message,
			);
		} finally {
			setSubmitting(false);
		}
	}

	function handleFormSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		void submitGeneration();
	}

	function handleInsertClick() {
		if (!generatedDraft) {
			return;
		}
		if (hasUnsavedContent && !confirmOverwrite) {
			setConfirmOverwrite(true);
			return;
		}
		onInsertDraft(generatedDraft);
		setGeneratedDraft(null);
		setConfirmOverwrite(false);
		onClose();
	}

	function handleDiscard() {
		setGeneratedDraft(null);
		setConfirmOverwrite(false);
		setErrorMessage(null);
	}

	const previewLang = generatedDraft?.language ?? language;
	const previewDir = poemDirection(previewLang);

	return (
		<div className="fixed inset-0 z-50 flex justify-end bg-ink/50">
			<dialog
				open
				aria-modal="true"
				aria-labelledby={titleId}
				className="static m-0 flex h-full w-full max-w-lg flex-col overflow-y-auto border-l border-hairline bg-surface p-6 text-ink shadow-xl"
			>
				<div className="flex items-start justify-between gap-3 border-b border-hairline pb-4">
					<div>
						<p className="text-xs font-semibold uppercase tracking-widest text-accent">
							Studio Assistant
						</p>
						<h2
							id={titleId}
							className="mt-1 font-display text-2xl font-semibold text-ink"
						>
							AI Draft Generator
						</h2>
						{generateQuota && (
							<p className="mt-1 text-xs text-muted">
								Daily quota: {generateQuota.remaining} of {generateQuota.limit}{" "}
								remaining
							</p>
						)}
					</div>
					<button
						type="button"
						aria-label="Close AI Draft drawer"
						onClick={onClose}
						className="inline-flex min-h-11 min-w-11 items-center justify-center rounded-lg border border-hairline bg-subtle px-3 text-xs font-medium text-ink transition-colors hover:border-accent"
					>
						Close
					</button>
				</div>

				<div className="mt-5 flex-1 space-y-5">
					{!isVerified && (
						<FormAlert variant="warning">
							Verify your email address to generate AI poem drafts.
						</FormAlert>
					)}

					{infoNotice && <FormAlert variant="warning">{infoNotice}</FormAlert>}

					{errorMessage && (
						<div
							role="alert"
							className="rounded-lg border border-danger/30 bg-canvas p-4"
						>
							<p className="text-xs font-semibold text-danger">
								Generation failed
							</p>
							<p className="mt-1 text-xs text-muted">{errorMessage}</p>
							{isVerified && !generatedDraft && (
								<button
									type="button"
									disabled={isWorking}
									onClick={() => void submitGeneration()}
									className="mt-3 inline-flex min-h-11 items-center rounded-lg bg-accent px-3.5 py-1.5 text-xs font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
								>
									Retry
								</button>
							)}
						</div>
					)}

					{activeJobId ? (
						<div
							aria-busy="true"
							aria-label="Generating AI poem draft"
							className="space-y-3 rounded-xl border border-hairline bg-canvas p-5"
						>
							<p className="text-sm font-medium text-ink">
								Composing your draft...
							</p>
							<p className="text-xs text-muted">
								Waiting for completion via live stream. You can keep this drawer
								open or close it safely.
							</p>
							<div className="h-5 w-2/3 animate-pulse rounded bg-subtle" />
							<div className="h-24 animate-pulse rounded bg-subtle" />
						</div>
					) : generatedDraft ? (
						<div className="space-y-4">
							<div className="rounded-xl border border-hairline bg-canvas p-5">
								<div className="flex items-center justify-between gap-2 border-b border-hairline pb-3">
									<span className="text-xs font-semibold uppercase tracking-wider text-muted">
										Draft preview
									</span>
									<span className="rounded-full border border-accent/30 bg-surface px-2.5 py-0.5 text-xs font-medium uppercase text-accent">
										{previewLang}
									</span>
								</div>

								<h3
									lang={previewLang}
									dir={previewDir}
									className={`bidi-plaintext ${poemTitleFontClass(previewLang)} mt-4 text-xl font-semibold text-ink`}
								>
									{generatedDraft.title}
								</h3>

								<p
									lang={previewLang}
									dir={previewDir}
									className={`bidi-plaintext ${poemFontClass(previewLang)} mt-3 whitespace-pre-wrap break-words text-base text-ink`}
								>
									{generatedDraft.content}
								</p>
							</div>

							{confirmOverwrite && (
								<div
									role="alert"
									className="space-y-3 rounded-xl border border-warning/40 bg-subtle p-4"
								>
									<p className="text-sm font-semibold text-warning">
										Replace current draft?
									</p>
									<p className="text-xs text-muted">
										Your editor already contains unsaved title or poem text.
										Inserting this AI draft will replace it.
									</p>
									<div className="flex flex-wrap gap-2">
										<button
											type="button"
											onClick={handleInsertClick}
											className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90"
										>
											Confirm replace
										</button>
										<button
											type="button"
											onClick={() => setConfirmOverwrite(false)}
											className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
										>
											Keep current
										</button>
									</div>
								</div>
							)}

							<div className="flex flex-wrap items-center justify-between gap-2">
								<button
									type="button"
									onClick={handleDiscard}
									className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
								>
									Discard
								</button>
								{!confirmOverwrite && (
									<button
										type="button"
										onClick={handleInsertClick}
										className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
									>
										Insert into editor
									</button>
								)}
							</div>
						</div>
					) : (
						<form
							onSubmit={handleFormSubmit}
							noValidate
							className="space-y-4 rounded-xl border border-hairline bg-canvas p-5"
						>
							<div>
								<div className="flex items-center justify-between gap-2">
									<label
										htmlFor={topicId}
										className="block text-sm font-medium text-ink"
									>
										Topic or imagery prompt
									</label>
									<span className="text-xs text-muted">
										{topicCharCount} / {MAX_TOPIC_CHARS}
									</span>
								</div>
								<textarea
									id={topicId}
									rows={3}
									value={topic}
									maxLength={MAX_TOPIC_CHARS}
									onChange={(e) => {
										setTopic(e.target.value);
										if (topicError) {
											setTopicError(undefined);
										}
									}}
									placeholder="e.g., autumn rain on old stone courtyards..."
									aria-invalid={Boolean(topicError)}
									aria-describedby={topicError ? topicErrId : undefined}
									className={`mt-1.5 ${INPUT_CLASS}`}
								/>
								<FieldError id={topicErrId} message={topicError} />
							</div>

							<div className="grid gap-4 sm:grid-cols-2">
								<div>
									<label
										htmlFor={languageId}
										className="block text-xs font-semibold uppercase tracking-wider text-muted"
									>
										Language
									</label>
									<select
										id={languageId}
										value={language}
										onChange={(e) => setLanguage(e.target.value)}
										className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
									>
										{languageOptions.map((lang) => (
											<option key={lang.code} value={lang.code}>
												{lang.name} ({lang.nativeName})
											</option>
										))}
									</select>
								</div>

								<div>
									<label
										htmlFor={lengthId}
										className="block text-xs font-semibold uppercase tracking-wider text-muted"
									>
										Length
									</label>
									<select
										id={lengthId}
										value={length}
										onChange={(e) => setLength(e.target.value as DraftLength)}
										className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
									>
										<option value="short">Short</option>
										<option value="medium">Medium</option>
										<option value="long">Long</option>
									</select>
								</div>
							</div>

							<div className="grid gap-4 sm:grid-cols-2">
								<div>
									<label
										htmlFor={styleId}
										className="block text-xs font-semibold uppercase tracking-wider text-muted"
									>
										Style (optional)
									</label>
									<input
										id={styleId}
										type="text"
										value={style}
										maxLength={MAX_STYLE_MOOD_CHARS}
										onChange={(e) => setStyle(e.target.value)}
										placeholder="e.g., ghazal, free verse"
										className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
									/>
								</div>

								<div>
									<label
										htmlFor={moodId}
										className="block text-xs font-semibold uppercase tracking-wider text-muted"
									>
										Mood (optional)
									</label>
									<input
										id={moodId}
										type="text"
										value={mood}
										maxLength={MAX_STYLE_MOOD_CHARS}
										onChange={(e) => setMood(e.target.value)}
										placeholder="e.g., melancholic, serene"
										className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
									/>
								</div>
							</div>

							<button
								type="submit"
								disabled={!isVerified || isWorking}
								className="inline-flex min-h-11 w-full items-center justify-center rounded-lg bg-accent px-5 py-2.5 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
							>
								{isWorking ? "Generating..." : "Generate draft"}
							</button>
						</form>
					)}
				</div>
			</dialog>
		</div>
	);
}
