import {
	type Pagination,
	type Poem,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Link } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import {
	DEFAULT_LANGUAGE_NAMES,
	SUPPORTED_POEM_LANGUAGES,
	formatPoemDate,
	poemDirection,
	poemFontClass,
	poemTitleFontClass,
} from "../../shared/poetry";
import { useLanguagesQuery } from "../auth/AuthPrimitives";
import { ShareCardModal } from "../poem/ShareCardModal";
import { PoemEngagementBar } from "../social/PoemEngagementBar";

interface UserPoemsPageData {
	data: Poem[];
	pagination: Pagination;
}

const MAX_CARD_LINES = 6;

function poemExcerpt(content: string): { text: string; truncated: boolean } {
	const lines = content.replace(/\r\n?/g, "\n").split("\n");
	if (lines.length <= MAX_CARD_LINES && content.length <= 420) {
		return { text: content, truncated: false };
	}
	const clippedLines = lines.slice(0, MAX_CARD_LINES).join("\n");
	const text =
		clippedLines.length > 420
			? `${clippedLines.slice(0, 420).trimEnd()}…`
			: `${clippedLines}\n…`;
	return { text, truncated: true };
}

export interface ProfilePoemsTabProps {
	username: string;
	isOwner: boolean;
}

export function ProfilePoemsTab({ username, isOwner }: ProfilePoemsTabProps) {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const { data: languages } = useLanguagesQuery();
	const normalizedUsername = username.trim().toLowerCase();

	const [languageFilter, setLanguageFilter] = useState<string>("");
	const [sharePoem, setSharePoem] = useState<Poem | null>(null);

	const {
		data,
		error,
		isPending,
		isError,
		isFetching,
		hasNextPage,
		isFetchingNextPage,
		fetchNextPage,
		refetch,
	} = useInfiniteQuery<UserPoemsPageData, unknown>({
		queryKey: [
			"user-poems",
			normalizedUsername,
			languageFilter,
			user?.id ?? "guest",
		],
		enabled: normalizedUsername.length > 0,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/users/{username}/poems", {
				params: {
					path: { username: normalizedUsername },
					query: {
						limit: 20,
						...(languageFilter ? { language: languageFilter } : {}),
						...(cursor ? { cursor } : {}),
					},
				},
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to load poems (HTTP ${result.response.status}).`,
				);
			}
			return {
				data: result.data?.data ?? [],
				pagination: result.data?.pagination ?? { hasMore: false },
			};
		},
		getNextPageParam: (lastPage) =>
			lastPage.pagination.hasMore ? lastPage.pagination.nextCursor : undefined,
	});

	const filterOptions =
		languages && languages.length > 0
			? languages.map((l) => ({ code: l.code, label: l.name }))
			: SUPPORTED_POEM_LANGUAGES.map((code) => ({
					code,
					label: DEFAULT_LANGUAGE_NAMES[code] ?? code.toUpperCase(),
				}));

	const poems = data?.pages.flatMap((page) => page.data) ?? [];

	return (
		<div className="space-y-5">
			<fieldset
				aria-label="Filter poems by language"
				className="flex flex-wrap items-center gap-2 border-0 p-0"
			>
				<button
					type="button"
					aria-pressed={languageFilter === ""}
					onClick={() => setLanguageFilter("")}
					className={[
						"min-h-11 rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors",
						languageFilter === ""
							? "border-accent bg-subtle text-accent"
							: "border-hairline bg-canvas text-muted hover:text-ink",
					].join(" ")}
				>
					All
				</button>
				{filterOptions.map((opt) => {
					const active = languageFilter === opt.code;
					return (
						<button
							key={opt.code}
							type="button"
							aria-pressed={active}
							onClick={() => setLanguageFilter(opt.code)}
							className={[
								"min-h-11 rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors",
								active
									? "border-accent bg-subtle text-accent"
									: "border-hairline bg-canvas text-muted hover:text-ink",
							].join(" ")}
						>
							{opt.label}
						</button>
					);
				})}
			</fieldset>

			{isPending ? (
				<div
					aria-busy="true"
					aria-label="Loading published poems"
					className="space-y-3"
				>
					<div className="h-32 animate-pulse rounded-xl border border-hairline bg-subtle" />
					<div className="h-32 animate-pulse rounded-xl border border-hairline bg-subtle" />
				</div>
			) : isError ? (
				<div
					role="alert"
					className="rounded-xl border border-danger/30 bg-canvas p-5"
				>
					<p className="text-sm font-semibold text-danger">
						Could not load poems
					</p>
					<p className="mt-1 text-xs text-muted">
						{extractApiErrorMessage(
							error,
							"Unable to load poems right now. Please try again.",
						)}
					</p>
					<button
						type="button"
						onClick={() => void refetch()}
						disabled={isFetching}
						className="mt-3 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{isFetching ? "Retrying..." : "Retry"}
					</button>
				</div>
			) : poems.length === 0 ? (
				<div className="rounded-xl border border-hairline bg-canvas p-6">
					<p className="text-sm font-medium text-ink">
						{languageFilter
							? `No published poems in ${DEFAULT_LANGUAGE_NAMES[languageFilter] ?? languageFilter.toUpperCase()} yet.`
							: "No published poems yet."}
					</p>
					<p className="mt-1 text-xs text-muted">
						{languageFilter
							? "Try switching the language filter above to see all published work."
							: isOwner
								? "Share your first verse in any of Qafia's supported languages."
								: `@${normalizedUsername} has not published any poems yet.`}
					</p>
					{languageFilter ? (
						<button
							type="button"
							onClick={() => setLanguageFilter("")}
							className="mt-4 inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
						>
							Show all languages
						</button>
					) : (
						isOwner && (
							<Link
								to="/write"
								className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
							>
								Write a poem
							</Link>
						)
					)}
				</div>
			) : (
				<div className="space-y-4">
					<ul className="space-y-4">
						{poems.map((poem) => {
							const dir = poemDirection(poem.language);
							const fontClass = poemFontClass(poem.language);
							const excerpt = poemExcerpt(poem.content);
							const dateLabel = formatPoemDate(
								poem.publishedAt ?? poem.createdAt,
							);
							const tags = poem.hashtags ?? [];

							return (
								<li key={poem.id}>
									<article className="rounded-xl border border-hairline bg-canvas p-5">
										<div className="flex flex-wrap items-start justify-between gap-2">
											<div className="min-w-0 flex-1">
												<h3
													lang={poem.language}
													dir={dir}
													className={`bidi-plaintext ${poemTitleFontClass(poem.language)} text-lg font-semibold text-ink`}
												>
													<Link
														to={`/p/${poem.id}`}
														className="transition-colors hover:text-accent"
													>
														{poem.title}
													</Link>
												</h3>
												{dateLabel && (
													<p className="mt-0.5 text-xs text-muted">
														{dateLabel}
													</p>
												)}
											</div>
											<span className="rounded-full border border-hairline bg-surface px-2.5 py-0.5 text-xs font-medium uppercase text-muted">
												{poem.language}
											</span>
										</div>

										<div
											lang={poem.language}
											dir={dir}
											className={`bidi-plaintext ${fontClass} mt-3 max-w-[65ch] whitespace-pre-wrap break-words text-base text-ink`}
										>
											{excerpt.text}
										</div>

										{tags.length > 0 && (
											<ul className="mt-3 flex flex-wrap gap-1.5">
												{tags.map((tag) => (
													<li
														key={tag}
														className="bidi-plaintext rounded-full border border-hairline bg-surface px-2.5 py-0.5 text-xs text-muted"
													>
														#{tag}
													</li>
												))}
											</ul>
										)}

										<div className="mt-4 space-y-3 border-t border-hairline pt-3">
											{poem.status === "published" && (
												<PoemEngagementBar poem={poem} compact />
											)}
											<div className="flex flex-wrap items-center justify-between gap-2">
												<Link
													to={`/p/${poem.id}`}
													className="inline-flex min-h-11 items-center text-xs font-medium text-accent hover:underline"
												>
													{excerpt.truncated ? "Read full poem" : "Open poem"}
												</Link>
												{poem.status === "published" && (
													<button
														type="button"
														onClick={() => setSharePoem(poem)}
														className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-surface px-3 py-1.5 text-xs font-medium text-ink transition-colors hover:border-accent"
													>
														Share Card
													</button>
												)}
											</div>
										</div>
									</article>
								</li>
							);
						})}
					</ul>

					{hasNextPage && (
						<div className="pt-2">
							<button
								type="button"
								onClick={() => void fetchNextPage()}
								disabled={isFetchingNextPage}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
							>
								{isFetchingNextPage ? "Loading more..." : "Load more"}
							</button>
						</div>
					)}
				</div>
			)}

			{sharePoem && (
				<ShareCardModal poem={sharePoem} onClose={() => setSharePoem(null)} />
			)}
		</div>
	);
}
