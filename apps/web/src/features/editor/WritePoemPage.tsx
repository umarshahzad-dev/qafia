import {
	type AIGeneratedDraft,
	type DetectLanguage,
	type Poem,
	type ProsodyResult,
	extractApiErrorDetail,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { type KeyboardEvent, useEffect, useId, useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	DEFAULT_LANGUAGE_NAMES,
	type PoemDirection,
	SUPPORTED_POEM_LANGUAGES,
	poemDirection,
	poemFontClass,
	poemTitleFontClass,
} from "../../shared/poetry";
import {
	FieldError,
	FormAlert,
	INPUT_CLASS,
	mapFieldErrors,
	useLanguagesQuery,
} from "../auth/AuthPrimitives";
import { ProsodyPanel } from "../poem/ProsodyPanel";
import { AIDraftDrawer } from "./AIDraftDrawer";
import { DraftsDrawer } from "./DraftsDrawer";
import {
	type DraftBackup,
	clearDraftBackup,
	draftDiffersFromSnapshot,
	readDraftBackup,
	writeDraftBackup,
} from "./draftStorage";

const MAX_TITLE_CHARS = 120;
const MIN_CONTENT_CHARS = 10;
const MAX_CONTENT_CHARS = 15000;
const MAX_SECONDARY_LANGUAGES = 2;
const MAX_HASHTAGS = 5;
const MAX_HASHTAG_CHARS = 30;
const DETECT_DEBOUNCE_MS = 500;
const PROSODY_DEBOUNCE_MS = 600;

class EditPoemNotFoundError extends Error {
	constructor() {
		super("Poem not found.");
		this.name = "EditPoemNotFoundError";
	}
}

interface EditorSnapshot {
	title: string;
	content: string;
	language: string;
	secondaryLanguages: string[];
	hashtags: string[];
}

function defaultPrimaryLanguage(raw?: string): string {
	const code = raw?.trim().toLowerCase() ?? "";
	return (SUPPORTED_POEM_LANGUAGES as readonly string[]).includes(code)
		? code
		: "en";
}

function normalizeHashtagToken(raw: string): {
	tag?: string;
	error?: string;
} {
	const stripped = raw.trim().replace(/^#+/, "");
	if (!stripped) {
		return {};
	}
	if (/\s/.test(stripped) || stripped.includes("#")) {
		return {
			error: "Hashtags cannot contain spaces or # and must be 1–30 characters.",
		};
	}
	const lowered = stripped.toLowerCase();
	if (Array.from(lowered).length > MAX_HASHTAG_CHARS) {
		return {
			error: "Each hashtag must be at most 30 characters.",
		};
	}
	return { tag: lowered };
}

export function WritePoemPage() {
	const { poemId } = useParams<{ poemId?: string }>();
	const isEditMode = Boolean(poemId?.trim());
	const activePoemId = poemId?.trim();

	const apiClient = useApiClient();
	const { user, refreshUser } = useAuth();
	const navigate = useNavigate();
	const queryClient = useQueryClient();
	const { data: languages } = useLanguagesQuery();

	const titleId = useId();
	const titleErrId = useId();
	const bodyId = useId();
	const bodyErrId = useId();
	const langId = useId();
	const langErrId = useId();
	const hashtagId = useId();
	const hashtagErrId = useId();

	const initialNewBaseline = useMemo<EditorSnapshot>(
		() => ({
			title: "",
			content: "",
			language: defaultPrimaryLanguage(user?.primaryLanguage),
			secondaryLanguages: [],
			hashtags: [],
		}),
		[user?.primaryLanguage],
	);

	const {
		data: existingPoem,
		error: loadError,
		isPending: loadPending,
		isError: loadIsError,
		isFetching: loadFetching,
		refetch: refetchPoem,
	} = useQuery<Poem, unknown>({
		queryKey: ["poem", activePoemId ?? "new", user?.id ?? "guest"],
		enabled: isEditMode && Boolean(activePoemId),
		queryFn: async () => {
			const result = await apiClient.GET("/api/v1/poems/{poemId}", {
				params: { path: { poemId: activePoemId ?? "" } },
			});
			if (result.response?.status === 404) {
				throw new EditPoemNotFoundError();
			}
			if (result.error !== undefined) {
				const detail = extractApiErrorDetail(result.error);
				if (detail.code === "NOT_FOUND") {
					throw new EditPoemNotFoundError();
				}
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load poem (HTTP ${result.response.status}).`,
				);
			}
			if (!result.data?.data) {
				throw new Error("Poem payload missing.");
			}
			return result.data.data;
		},
	});

	const [hydratedKey, setHydratedKey] = useState<string | null>(null);
	const [title, setTitle] = useState("");
	const [content, setContent] = useState("");
	const [language, setLanguage] = useState<string>(() =>
		defaultPrimaryLanguage(user?.primaryLanguage),
	);
	const [secondaryLanguages, setSecondaryLanguages] = useState<string[]>([]);
	const [hashtags, setHashtags] = useState<string[]>([]);
	const [hashtagInput, setHashtagInput] = useState("");
	const [dirOverride, setDirOverride] = useState<PoemDirection | null>(null);

	const [pendingRestore, setPendingRestore] = useState<DraftBackup | null>(
		null,
	);
	const [detection, setDetection] = useState<DetectLanguage | null>(null);
	const [dismissedDetectionLang, setDismissedDetectionLang] = useState<
		string | null
	>(null);

	const [prosody, setProsody] = useState<ProsodyResult | null>(null);
	const [prosodyLoading, setProsodyLoading] = useState(false);
	const [prosodyError, setProsodyError] = useState<string | null>(null);

	const [submitting, setSubmitting] = useState<"draft" | "publish" | null>(
		null,
	);
	const [formError, setFormError] = useState<string | null>(null);
	const [formSuccess, setFormSuccess] = useState<string | null>(null);
	const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
	const [hashtagClientError, setHashtagClientError] = useState<
		string | undefined
	>(undefined);
	const [showAIDraftDrawer, setShowAIDraftDrawer] = useState(false);

	// Hydrate state when entering /write or /write/:poemId
	const targetHydrationKey = `${user?.id ?? "guest"}:${isEditMode ? (activePoemId ?? "") : "new"}`;

	useEffect(() => {
		if (!isEditMode) {
			if (hydratedKey === targetHydrationKey) {
				return;
			}
			setTitle(initialNewBaseline.title);
			setContent(initialNewBaseline.content);
			setLanguage(initialNewBaseline.language);
			setSecondaryLanguages([]);
			setHashtags([]);
			setHashtagInput("");
			setDirOverride(null);
			setProsody(null);
			setDetection(null);
			setDismissedDetectionLang(null);
			setFormError(null);
			setFormSuccess(null);
			setFieldErrors({});
			const backup = readDraftBackup(user?.id, undefined);
			if (backup && draftDiffersFromSnapshot(backup, initialNewBaseline)) {
				setPendingRestore(backup);
			} else {
				setPendingRestore(null);
			}
			setHydratedKey(targetHydrationKey);
			return;
		}

		if (!existingPoem || !activePoemId) {
			return;
		}
		if (hydratedKey === targetHydrationKey) {
			return;
		}
		const loadedBaseline: EditorSnapshot = {
			title: existingPoem.title,
			content: existingPoem.content,
			language: existingPoem.language,
			secondaryLanguages: existingPoem.secondaryLanguages ?? [],
			hashtags: existingPoem.hashtags ?? [],
		};
		setTitle(loadedBaseline.title);
		setContent(loadedBaseline.content);
		setLanguage(loadedBaseline.language);
		setSecondaryLanguages(loadedBaseline.secondaryLanguages);
		setHashtags(loadedBaseline.hashtags);
		setHashtagInput("");
		setDirOverride(null);
		setProsody(existingPoem.prosodyResult ?? null);
		setDetection(null);
		setDismissedDetectionLang(null);
		setFormError(null);
		setFormSuccess(null);
		setFieldErrors({});
		const backup = readDraftBackup(user?.id, activePoemId);
		if (backup && draftDiffersFromSnapshot(backup, loadedBaseline)) {
			setPendingRestore(backup);
		} else {
			setPendingRestore(null);
		}
		setHydratedKey(targetHydrationKey);
	}, [
		isEditMode,
		activePoemId,
		existingPoem,
		hydratedKey,
		targetHydrationKey,
		user?.id,
		initialNewBaseline,
	]);

	const baseline: EditorSnapshot = useMemo(() => {
		if (isEditMode && existingPoem) {
			return {
				title: existingPoem.title,
				content: existingPoem.content,
				language: existingPoem.language,
				secondaryLanguages: existingPoem.secondaryLanguages ?? [],
				hashtags: existingPoem.hashtags ?? [],
			};
		}
		return initialNewBaseline;
	}, [isEditMode, existingPoem, initialNewBaseline]);

	const isDirty = useMemo(() => {
		if (hydratedKey !== targetHydrationKey) {
			return false;
		}
		return (
			title !== baseline.title ||
			content !== baseline.content ||
			language !== baseline.language ||
			secondaryLanguages.join(",") !== baseline.secondaryLanguages.join(",") ||
			hashtags.join(",") !== baseline.hashtags.join(",")
		);
	}, [
		hydratedKey,
		targetHydrationKey,
		title,
		content,
		language,
		secondaryLanguages,
		hashtags,
		baseline,
	]);

	// Auto-backup to sessionStorage when dirty
	useEffect(() => {
		if (!hydratedKey) {
			return;
		}
		if (isDirty) {
			writeDraftBackup(user?.id, activePoemId, {
				title,
				content,
				language,
				secondaryLanguages,
				hashtags,
				dirOverride,
			});
		}
	}, [
		hydratedKey,
		isDirty,
		user?.id,
		activePoemId,
		title,
		content,
		language,
		secondaryLanguages,
		hashtags,
		dirOverride,
	]);

	// Warn before browser tab close / reload while dirty
	useEffect(() => {
		if (!isDirty) {
			return;
		}
		function handleBeforeUnload(event: BeforeUnloadEvent) {
			event.preventDefault();
			event.returnValue = "";
		}
		window.addEventListener("beforeunload", handleBeforeUnload);
		return () => window.removeEventListener("beforeunload", handleBeforeUnload);
	}, [isDirty]);

	// Debounced (500ms) script detection
	useEffect(() => {
		const trimmed = content.trim();
		if (trimmed.length < MIN_CONTENT_CHARS) {
			setDetection(null);
			return;
		}
		if (typeof apiClient.POST !== "function") {
			return;
		}
		let cancelled = false;
		const timer = window.setTimeout(() => {
			void (async () => {
				try {
					const result = await apiClient.POST("/api/v1/poems/detect-language", {
						body: { text: content },
					});
					if (!cancelled && result.data?.data) {
						setDetection(result.data.data);
					}
				} catch {
					// Detection hint is non-blocking.
				}
			})();
		}, DETECT_DEBOUNCE_MS);
		return () => {
			cancelled = true;
			window.clearTimeout(timer);
		};
	}, [apiClient, content]);

	// Debounced (600ms) live prosody preview
	useEffect(() => {
		const trimmed = content.trim();
		if (trimmed.length < MIN_CONTENT_CHARS) {
			setProsodyLoading(false);
			setProsodyError(null);
			if (!isEditMode) {
				setProsody(null);
			}
			return;
		}
		if (typeof apiClient.POST !== "function") {
			return;
		}
		let cancelled = false;
		const timer = window.setTimeout(() => {
			void (async () => {
				setProsodyLoading(true);
				setProsodyError(null);
				try {
					const result = await apiClient.POST("/api/v1/poems/preview-prosody", {
						body: { language, content },
					});
					if (cancelled) {
						return;
					}
					if (result.error !== undefined) {
						setProsodyError(
							extractApiErrorMessage(
								result.error,
								"Live prosody preview temporarily unavailable.",
							),
						);
						return;
					}
					if (result.data?.data) {
						setProsody(result.data.data);
					}
				} catch (err) {
					if (!cancelled) {
						setProsodyError(
							extractApiErrorMessage(
								err,
								"Live prosody preview temporarily unavailable.",
							),
						);
					}
				} finally {
					if (!cancelled) {
						setProsodyLoading(false);
					}
				}
			})();
		}, PROSODY_DEBOUNCE_MS);
		return () => {
			cancelled = true;
			window.clearTimeout(timer);
		};
	}, [apiClient, content, language, isEditMode]);

	if (isEditMode) {
		if (loadPending) {
			return (
				<section
					aria-busy="true"
					aria-label="Loading poem editor"
					className="space-y-4 rounded-xl border border-hairline bg-surface p-6"
				>
					<div className="h-7 w-48 animate-pulse rounded bg-subtle" />
					<div className="h-11 w-full animate-pulse rounded-lg bg-subtle" />
					<div className="h-56 w-full animate-pulse rounded-lg bg-subtle" />
				</section>
			);
		}

		if (loadIsError) {
			if (loadError instanceof EditPoemNotFoundError) {
				return (
					<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
						<p className="text-xs font-semibold uppercase tracking-widest text-accent">
							404
						</p>
						<h1 className="mt-2 font-display text-2xl font-semibold text-ink">
							Poem not found
						</h1>
						<p className="mt-2 text-sm text-muted">
							This poem does not exist or you do not have access to edit it.
						</p>
						<Link
							to="/write"
							className="mt-5 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
						>
							Write a new poem
						</Link>
					</section>
				);
			}
			return (
				<section
					role="alert"
					className="rounded-xl border border-danger/30 bg-surface p-6"
				>
					<h1 className="text-base font-semibold text-danger">
						Could not load poem for editing
					</h1>
					<p className="mt-1.5 text-sm text-muted">
						{extractApiErrorMessage(
							loadError,
							"Unable to load this poem right now. Please try again.",
						)}
					</p>
					<button
						type="button"
						onClick={() => void refetchPoem()}
						disabled={loadFetching}
						className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{loadFetching ? "Retrying..." : "Retry"}
					</button>
				</section>
			);
		}

		if (existingPoem && user && existingPoem.author.id !== user.id) {
			return (
				<section className="rounded-xl border border-hairline bg-surface p-6 sm:p-8">
					<h1 className="font-display text-2xl font-semibold text-ink">
						Edit access restricted
					</h1>
					<p className="mt-2 text-sm text-muted">
						Only the author can edit this poem.
					</p>
					<Link
						to={`/p/${existingPoem.id}`}
						className="mt-5 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
					>
						Read poem
					</Link>
				</section>
			);
		}
	}

	const availableLanguages =
		languages && languages.length > 0
			? languages
			: SUPPORTED_POEM_LANGUAGES.map((code) => ({
					code,
					name: DEFAULT_LANGUAGE_NAMES[code] ?? code.toUpperCase(),
					nativeName: DEFAULT_LANGUAGE_NAMES[code] ?? code.toUpperCase(),
					direction: poemDirection(code),
				}));

	const defaultDir = poemDirection(language);
	const effectiveDir = dirOverride ?? defaultDir;
	const fontClass = poemFontClass(language);
	const titleFontClass = poemTitleFontClass(language);
	const titleCharCount = Array.from(title.trim()).length;
	const contentCharCount = Array.from(content).length;
	const isVerified = Boolean(user?.emailVerified);

	const showDetectionChip =
		detection !== null &&
		detection.confidence >= 0.5 &&
		detection.language !== language &&
		detection.language !== dismissedDetectionLang;

	function handlePrimaryLanguageChange(nextLang: string) {
		setLanguage(nextLang);
		setDirOverride(null);
		setSecondaryLanguages((prev) => prev.filter((code) => code !== nextLang));
		setDismissedDetectionLang(null);
	}

	function handleToggleSecondary(code: string) {
		if (code === language) {
			return;
		}
		setSecondaryLanguages((prev) => {
			if (prev.includes(code)) {
				return prev.filter((item) => item !== code);
			}
			if (prev.length >= MAX_SECONDARY_LANGUAGES) {
				return prev;
			}
			return [...prev, code];
		});
	}

	function commitHashtagTokens(rawChunk: string): {
		tags: string[];
		error?: string;
	} {
		const parts = rawChunk
			.split(",")
			.map((p) => p.trim())
			.filter(Boolean);
		if (parts.length === 0) {
			return { tags: hashtags };
		}
		const next = [...hashtags];
		let nextErr: string | undefined;
		for (const part of parts) {
			if (next.length >= MAX_HASHTAGS) {
				nextErr = "You can add at most 5 hashtags.";
				break;
			}
			const parsed = normalizeHashtagToken(part);
			if (parsed.error) {
				nextErr = parsed.error;
				break;
			}
			if (parsed.tag && !next.includes(parsed.tag)) {
				next.push(parsed.tag);
			}
		}
		setHashtagClientError(nextErr);
		setHashtags(next);
		if (!nextErr) {
			setHashtagInput("");
		}
		return { tags: next, error: nextErr };
	}

	function handleHashtagKeyDown(event: KeyboardEvent<HTMLInputElement>) {
		if (event.key === "Enter" || event.key === ",") {
			event.preventDefault();
			commitHashtagTokens(hashtagInput);
		} else if (
			event.key === "Backspace" &&
			hashtagInput === "" &&
			hashtags.length > 0
		) {
			setHashtags((prev) => prev.slice(0, -1));
			setHashtagClientError(undefined);
		}
	}

	function handleRestoreBackup() {
		if (!pendingRestore) {
			return;
		}
		setTitle(pendingRestore.title);
		setContent(pendingRestore.content);
		setLanguage(pendingRestore.language);
		setSecondaryLanguages(pendingRestore.secondaryLanguages);
		setHashtags(pendingRestore.hashtags);
		setDirOverride(pendingRestore.dirOverride);
		setPendingRestore(null);
		setFormSuccess("Draft restored from local session backup.");
	}

	function handleDiscardBackup() {
		clearDraftBackup(user?.id, activePoemId);
		setPendingRestore(null);
	}

	async function handleSubmit(wantPublish: boolean) {
		if (submitting) {
			return;
		}
		if (wantPublish && !isVerified) {
			setFormError(
				"Verify your email address before publishing. You can save as a draft now.",
			);
			return;
		}

		let finalTags = hashtags;
		if (hashtagInput.trim()) {
			const committed = commitHashtagTokens(hashtagInput);
			finalTags = committed.tags;
			if (committed.error) {
				setFormError("Please fix the highlighted fields.");
				return;
			}
		} else if (hashtagClientError) {
			setFormError("Please fix the highlighted fields.");
			return;
		}

		const localErrors: Record<string, string> = {};
		const trimmedTitle = title.trim();
		if (
			Array.from(trimmedTitle).length < 1 ||
			Array.from(trimmedTitle).length > MAX_TITLE_CHARS
		) {
			localErrors.title = "Title must be between 1 and 120 characters.";
		}
		if (
			content.trim().length === 0 ||
			contentCharCount < MIN_CONTENT_CHARS ||
			contentCharCount > MAX_CONTENT_CHARS
		) {
			localErrors.content =
				"Poem body must be between 10 and 15000 characters.";
		}
		if (Object.keys(localErrors).length > 0) {
			setFieldErrors(localErrors);
			setFormError("Please fix the highlighted fields.");
			return;
		}

		setSubmitting(wantPublish ? "publish" : "draft");
		setFormError(null);
		setFormSuccess(null);
		setFieldErrors({});

		try {
			if (!isEditMode) {
				const result = await apiClient.POST("/api/v1/poems", {
					body: {
						title: trimmedTitle,
						content,
						language,
						secondaryLanguages,
						hashtags: finalTags,
						publish: wantPublish,
					},
				});
				if (result.error !== undefined) {
					const detail = extractApiErrorDetail(result.error);
					setFieldErrors(mapFieldErrors(detail.fields));
					setFormError(detail.message);
					return;
				}
				const created = result.data?.data;
				if (!created) {
					setFormError("Poem response was missing.");
					return;
				}
				const addedLanguage = result.data?.meta?.addedLanguage;
				if (addedLanguage) {
					await refreshUser();
				}
				clearDraftBackup(user?.id, undefined);
				if (user?.id) {
					queryClient.setQueryData(["poem", created.id, user.id], created);
				}
				await Promise.all([
					queryClient.invalidateQueries({ queryKey: ["my-poems"] }),
					...(user?.username
						? [
								queryClient.invalidateQueries({
									queryKey: ["user-poems", user.username.toLowerCase()],
								}),
								queryClient.invalidateQueries({
									queryKey: ["profile", user.username.toLowerCase()],
								}),
							]
						: []),
				]);
				if (wantPublish) {
					navigate(`/p/${created.id}`, {
						state: addedLanguage ? { addedLanguage } : undefined,
					});
				} else {
					setHydratedKey(`${user?.id ?? "guest"}:${created.id}`);
					navigate(`/write/${created.id}`, { replace: true });
					setFormSuccess("Draft saved.");
				}
				return;
			}

			if (!activePoemId) {
				return;
			}

			const patchResult = await apiClient.PATCH("/api/v1/poems/{poemId}", {
				params: { path: { poemId: activePoemId } },
				body: {
					title: trimmedTitle,
					content,
					language,
					secondaryLanguages,
					hashtags: finalTags,
				},
			});
			if (patchResult.error !== undefined) {
				const detail = extractApiErrorDetail(patchResult.error);
				setFieldErrors(mapFieldErrors(detail.fields));
				setFormError(detail.message);
				return;
			}
			let savedPoem = patchResult.data?.data;
			if (!savedPoem) {
				setFormError("Updated poem response was missing.");
				return;
			}

			let addedLanguage: string | undefined;
			if (wantPublish && savedPoem.status !== "published") {
				const pubResult = await apiClient.POST(
					"/api/v1/poems/{poemId}/publish",
					{
						params: { path: { poemId: activePoemId } },
					},
				);
				if (pubResult.error !== undefined) {
					const detail = extractApiErrorDetail(pubResult.error);
					setFieldErrors(mapFieldErrors(detail.fields));
					setFormError(detail.message);
					return;
				}
				if (pubResult.data?.data) {
					savedPoem = pubResult.data.data;
				}
				addedLanguage = pubResult.data?.meta?.addedLanguage;
				if (addedLanguage) {
					await refreshUser();
				}
			}

			clearDraftBackup(user?.id, activePoemId);
			setPendingRestore(null);
			if (user?.id) {
				queryClient.setQueryData(["poem", savedPoem.id, user.id], savedPoem);
			}
			await Promise.all([
				queryClient.invalidateQueries({ queryKey: ["poem", activePoemId] }),
				queryClient.invalidateQueries({ queryKey: ["my-poems"] }),
				...(user?.username
					? [
							queryClient.invalidateQueries({
								queryKey: ["user-poems", user.username.toLowerCase()],
							}),
							queryClient.invalidateQueries({
								queryKey: ["profile", user.username.toLowerCase()],
							}),
						]
					: []),
			]);

			if (wantPublish) {
				navigate(`/p/${savedPoem.id}`, {
					state: addedLanguage ? { addedLanguage } : undefined,
				});
			} else {
				setFormSuccess("Changes saved.");
			}
		} catch (err) {
			setFormError(extractApiErrorMessage(err, "Unable to save poem."));
		} finally {
			setSubmitting(null);
		}
	}

	const isAlreadyPublished = existingPoem?.status === "published";
	const detectedLangName = detection
		? (DEFAULT_LANGUAGE_NAMES[detection.language] ??
			detection.language.toUpperCase())
		: "";

	return (
		<div className="space-y-6">
			<header className="flex flex-wrap items-center justify-between gap-3">
				<div>
					<p className="text-xs font-semibold uppercase tracking-widest text-accent">
						{isEditMode ? "Edit verse" : "Compose"}
					</p>
					<h1 className="mt-1 font-display text-2xl font-semibold tracking-tight text-ink sm:text-3xl">
						{isEditMode ? "Refine your poem" : "Write a poem"}
					</h1>
				</div>
				<div className="flex flex-wrap items-center gap-2">
					<button
						type="button"
						onClick={() => setShowAIDraftDrawer(true)}
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
					>
						AI Draft
					</button>
					{isEditMode && activePoemId && (
						<Link
							to={`/p/${activePoemId}`}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
						>
							View poem
						</Link>
					)}
				</div>
			</header>

			<DraftsDrawer activePoemId={activePoemId} />

			{pendingRestore && (
				<aside
					aria-label="Unsaved local draft backup"
					className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-warning/40 bg-surface p-4"
				>
					<div className="min-w-0">
						<p className="text-sm font-semibold text-warning">
							Unsaved draft found in this session
						</p>
						<p className="mt-0.5 text-xs text-muted">
							Restore your local edits or discard them to continue with the
							current version.
						</p>
					</div>
					<div className="flex flex-wrap items-center gap-2">
						<button
							type="button"
							onClick={handleRestoreBackup}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-3.5 py-2 text-xs font-medium text-surface transition-opacity hover:opacity-90"
						>
							Restore draft
						</button>
						<button
							type="button"
							onClick={handleDiscardBackup}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							Discard backup
						</button>
					</div>
				</aside>
			)}

			{!isVerified && (
				<FormAlert variant="warning">
					Verify your email address to publish poems. Drafts can be saved at any
					time.
				</FormAlert>
			)}

			{formError && <FormAlert variant="error">{formError}</FormAlert>}
			{formSuccess && <FormAlert variant="success">{formSuccess}</FormAlert>}

			<form
				onSubmit={(e) => {
					e.preventDefault();
					void handleSubmit(false);
				}}
				noValidate
				className="space-y-5 rounded-xl border border-hairline bg-surface p-6"
			>
				<div className="flex flex-wrap items-end justify-between gap-4">
					<div className="min-w-[180px] flex-1">
						<label
							htmlFor={langId}
							className="block text-xs font-semibold uppercase tracking-wider text-muted"
						>
							Primary language
						</label>
						<select
							id={langId}
							value={language}
							onChange={(e) => handlePrimaryLanguageChange(e.target.value)}
							aria-invalid={Boolean(fieldErrors.language)}
							aria-describedby={fieldErrors.language ? langErrId : undefined}
							className={`mt-1.5 min-h-11 ${INPUT_CLASS}`}
						>
							{availableLanguages.map((lang) => (
								<option key={lang.code} value={lang.code}>
									{lang.name} ({lang.nativeName})
								</option>
							))}
						</select>
						<FieldError id={langErrId} message={fieldErrors.language} />
					</div>

					<div>
						<span className="block text-xs font-semibold uppercase tracking-wider text-muted">
							Editor direction
						</span>
						<button
							type="button"
							aria-pressed={effectiveDir === "rtl"}
							onClick={() =>
								setDirOverride(effectiveDir === "rtl" ? "ltr" : "rtl")
							}
							className="mt-1.5 inline-flex min-h-11 items-center gap-2 rounded-lg border border-hairline bg-subtle px-3.5 py-2 text-xs font-medium text-ink transition-colors hover:border-accent"
						>
							<span>Direction:</span>
							<span className="font-mono font-semibold uppercase text-accent">
								{effectiveDir}
							</span>
						</button>
					</div>
				</div>

				{showDetectionChip && detection && (
					<div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-accent/30 bg-subtle px-3.5 py-2.5 text-xs">
						<span className="text-ink">
							Detected <span className="font-semibold">{detectedLangName}</span>{" "}
							script in your draft.
						</span>
						<div className="flex items-center gap-2">
							<button
								type="button"
								onClick={() => handlePrimaryLanguageChange(detection.language)}
								className="inline-flex min-h-11 items-center rounded-lg bg-accent px-3 py-1.5 text-xs font-medium text-surface transition-opacity hover:opacity-90"
							>
								Switch to {detectedLangName}
							</button>
							<button
								type="button"
								onClick={() => setDismissedDetectionLang(detection.language)}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-2.5 py-1.5 text-xs text-muted hover:text-ink"
							>
								Dismiss
							</button>
						</div>
					</div>
				)}

				<div>
					<div className="flex items-center justify-between gap-2">
						<label
							htmlFor={titleId}
							className="block text-sm font-medium text-ink"
						>
							Title
						</label>
						<span className="text-xs text-muted">
							{titleCharCount} / {MAX_TITLE_CHARS}
						</span>
					</div>
					<input
						id={titleId}
						type="text"
						lang={language}
						dir={effectiveDir}
						value={title}
						onChange={(e) => setTitle(e.target.value)}
						maxLength={MAX_TITLE_CHARS}
						placeholder="Title of your poem..."
						aria-invalid={Boolean(fieldErrors.title)}
						aria-describedby={fieldErrors.title ? titleErrId : undefined}
						className={`bidi-plaintext ${titleFontClass} mt-1.5 min-h-11 w-full rounded-lg border border-hairline bg-subtle px-3.5 py-2.5 text-lg text-ink placeholder:text-muted focus:border-accent focus:outline-none`}
					/>
					<FieldError id={titleErrId} message={fieldErrors.title} />
				</div>

				<div>
					<div className="flex items-center justify-between gap-2">
						<label
							htmlFor={bodyId}
							className="block text-sm font-medium text-ink"
						>
							Poem body
						</label>
						<span className="text-xs text-muted">
							{contentCharCount} / {MAX_CONTENT_CHARS}
						</span>
					</div>
					<textarea
						id={bodyId}
						rows={12}
						lang={language}
						dir={effectiveDir}
						value={content}
						onChange={(e) => setContent(e.target.value)}
						maxLength={MAX_CONTENT_CHARS}
						placeholder="Write your verses here. Blank lines separate stanzas..."
						aria-invalid={Boolean(fieldErrors.content)}
						aria-describedby={fieldErrors.content ? bodyErrId : undefined}
						className={`bidi-plaintext ${fontClass} mt-1.5 w-full whitespace-pre-wrap break-words rounded-lg border border-hairline bg-subtle p-4 text-base text-ink placeholder:text-muted focus:border-accent focus:outline-none sm:text-lg`}
					/>
					<FieldError id={bodyErrId} message={fieldErrors.content} />
				</div>

				<fieldset className="space-y-2 border-0 p-0">
					<legend className="text-xs font-semibold uppercase tracking-wider text-muted">
						Secondary languages (optional, up to {MAX_SECONDARY_LANGUAGES})
					</legend>
					<div className="flex flex-wrap gap-2">
						{availableLanguages
							.filter((lang) => lang.code !== language)
							.map((lang) => {
								const selected = secondaryLanguages.includes(lang.code);
								const disabled =
									!selected &&
									secondaryLanguages.length >= MAX_SECONDARY_LANGUAGES;
								return (
									<button
										key={lang.code}
										type="button"
										aria-pressed={selected}
										disabled={disabled}
										onClick={() => handleToggleSecondary(lang.code)}
										className={[
											"inline-flex min-h-11 items-center gap-1.5 rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors",
											selected
												? "border-accent bg-subtle text-accent"
												: "border-hairline bg-canvas text-ink hover:border-accent/60",
											disabled ? "cursor-not-allowed opacity-50" : "",
										].join(" ")}
									>
										<span>{lang.name}</span>
										<span className="font-mono uppercase text-[10px] text-muted">
											{lang.code}
										</span>
									</button>
								);
							})}
					</div>
					{fieldErrors.secondaryLanguages && (
						<p role="alert" className="text-xs font-medium text-danger">
							{fieldErrors.secondaryLanguages}
						</p>
					)}
				</fieldset>

				<div>
					<label
						htmlFor={hashtagId}
						className="block text-xs font-semibold uppercase tracking-wider text-muted"
					>
						Hashtags (optional, up to {MAX_HASHTAGS})
					</label>
					{hashtags.length > 0 && (
						<ul className="mt-2 flex flex-wrap gap-2">
							{hashtags.map((tag) => (
								<li
									key={tag}
									className="inline-flex items-center gap-1.5 rounded-full border border-hairline bg-subtle px-3 py-1 text-xs text-ink"
								>
									<span className="bidi-plaintext">#{tag}</span>
									<button
										type="button"
										aria-label={`Remove hashtag ${tag}`}
										onClick={() => {
											setHashtags((prev) =>
												prev.filter((item) => item !== tag),
											);
											setHashtagClientError(undefined);
										}}
										className="inline-flex h-5 w-5 items-center justify-center rounded-full text-muted hover:text-danger"
									>
										×
									</button>
								</li>
							))}
						</ul>
					)}
					<div className="mt-2 flex gap-2">
						<input
							id={hashtagId}
							type="text"
							value={hashtagInput}
							onChange={(e) => {
								setHashtagInput(e.target.value);
								if (hashtagClientError) {
									setHashtagClientError(undefined);
								}
							}}
							onKeyDown={handleHashtagKeyDown}
							disabled={hashtags.length >= MAX_HASHTAGS}
							placeholder="Type a tag and press Enter or comma..."
							aria-invalid={Boolean(hashtagClientError || fieldErrors.hashtags)}
							aria-describedby={
								hashtagClientError || fieldErrors.hashtags
									? hashtagErrId
									: undefined
							}
							className={`min-h-11 flex-1 ${INPUT_CLASS} disabled:opacity-60`}
						/>
						<button
							type="button"
							disabled={hashtags.length >= MAX_HASHTAGS || !hashtagInput.trim()}
							onClick={() => commitHashtagTokens(hashtagInput)}
							className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-xs font-medium text-ink transition-colors hover:border-accent disabled:opacity-50"
						>
							Add tag
						</button>
					</div>
					<FieldError
						id={hashtagErrId}
						message={hashtagClientError ?? fieldErrors.hashtags}
					/>
				</div>

				<div className="flex flex-wrap items-center justify-end gap-3 border-t border-hairline pt-4">
					<button
						type="submit"
						disabled={submitting !== null}
						className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
					>
						{submitting === "draft"
							? "Saving..."
							: isEditMode
								? "Save changes"
								: "Save draft"}
					</button>

					{!isAlreadyPublished && (
						<button
							type="button"
							disabled={!isVerified || submitting !== null}
							onClick={() => void handleSubmit(true)}
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-5 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-50"
						>
							{submitting === "publish" ? "Publishing..." : "Publish poem"}
						</button>
					)}
				</div>
			</form>

			<ProsodyPanel
				title="Live prosody"
				prosody={prosody}
				isLoading={prosodyLoading}
				error={prosodyError}
			/>

			<AIDraftDrawer
				open={showAIDraftDrawer}
				onClose={() => setShowAIDraftDrawer(false)}
				currentLanguage={language}
				availableLanguages={availableLanguages}
				hasUnsavedContent={title.trim().length > 0 || content.trim().length > 0}
				onInsertDraft={(draft: AIGeneratedDraft) => {
					setTitle(draft.title);
					setContent(draft.content);
					handlePrimaryLanguageChange(defaultPrimaryLanguage(draft.language));
					setFieldErrors({});
					setFormError(null);
					setFormSuccess("AI draft inserted into editor.");
				}}
			/>
		</div>
	);
}
