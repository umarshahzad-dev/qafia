import {
	type Pagination,
	type SearchResult,
	extractApiErrorMessage,
} from "@qafia/api-client";
import { useInfiniteQuery } from "@tanstack/react-query";
import { type FormEvent, useEffect, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useAuth } from "../../app/auth";
import { useApiClient } from "../../app/providers";
import { useLanguagesQuery } from "../auth/AuthPrimitives";
import { PoemCard } from "../feed/PoemCard";
import { WriterCard } from "../feed/WriterCard";
import {
	buildLanguageOptions,
	normalizeSupportedLanguageCode,
} from "../feed/discoveryUtils";

type SearchType = "all" | "poems" | "users";

interface SearchPageData {
	data: SearchResult;
	pagination: Pagination;
}

const SEARCH_DEBOUNCE_MS = 350;
const SEARCH_SKELETON_KEYS = ["sr-sk-1", "sr-sk-2", "sr-sk-3"] as const;

function parseSearchType(raw: string | null): SearchType {
	const value = (raw ?? "all").trim().toLowerCase();
	if (value === "poems" || value === "users") {
		return value;
	}
	return "all";
}

export function SearchPage() {
	const apiClient = useApiClient();
	const { user } = useAuth();
	const [searchParams, setSearchParams] = useSearchParams();
	const { data: languages } = useLanguagesQuery();

	const urlQ = searchParams.get("q") ?? "";
	const activeQuery = urlQ.trim();
	const searchType = parseSearchType(searchParams.get("type"));
	const languageFilter =
		normalizeSupportedLanguageCode(searchParams.get("language")) ?? "";

	const [inputValue, setInputValue] = useState(urlQ);
	const debounceTimerRef = useRef<number | null>(null);

	useEffect(() => {
		setInputValue(urlQ);
	}, [urlQ]);

	useEffect(() => {
		return () => {
			if (debounceTimerRef.current !== null) {
				window.clearTimeout(debounceTimerRef.current);
			}
		};
	}, []);

	function commitSearchParams({
		q = inputValue,
		type = searchType,
		language = languageFilter,
	}: {
		q?: string;
		type?: SearchType;
		language?: string;
	}) {
		const next = new URLSearchParams();
		const trimmedQ = q.trim();
		if (trimmedQ) {
			next.set("q", trimmedQ);
		}
		if (type !== "all") {
			next.set("type", type);
		}
		if (language) {
			next.set("language", language);
		}
		setSearchParams(next);
	}

	function handleInputChange(nextValue: string) {
		setInputValue(nextValue);
		if (debounceTimerRef.current !== null) {
			window.clearTimeout(debounceTimerRef.current);
		}
		debounceTimerRef.current = window.setTimeout(() => {
			debounceTimerRef.current = null;
			commitSearchParams({ q: nextValue });
		}, SEARCH_DEBOUNCE_MS);
	}

	function handleSubmit(event: FormEvent<HTMLFormElement>) {
		event.preventDefault();
		if (debounceTimerRef.current !== null) {
			window.clearTimeout(debounceTimerRef.current);
			debounceTimerRef.current = null;
		}
		commitSearchParams({ q: inputValue });
	}

	function handleTypeChange(nextType: SearchType) {
		if (debounceTimerRef.current !== null) {
			window.clearTimeout(debounceTimerRef.current);
			debounceTimerRef.current = null;
		}
		commitSearchParams({ q: inputValue, type: nextType });
	}

	function handleLanguageChange(nextLanguage: string) {
		if (debounceTimerRef.current !== null) {
			window.clearTimeout(debounceTimerRef.current);
			debounceTimerRef.current = null;
		}
		commitSearchParams({ q: inputValue, language: nextLanguage });
	}

	const searchQuery = useInfiniteQuery<SearchPageData, unknown>({
		queryKey: [
			"search",
			activeQuery,
			searchType,
			languageFilter,
			user?.id ?? "guest",
		],
		enabled: activeQuery.length > 0,
		initialPageParam: undefined as string | undefined,
		queryFn: async ({ pageParam }) => {
			const cursor = typeof pageParam === "string" ? pageParam : undefined;
			const result = await apiClient.GET("/api/v1/search", {
				params: {
					query: {
						q: activeQuery,
						type: searchType,
						...(languageFilter ? { language: languageFilter } : {}),
						limit: 20,
						...(cursor ? { cursor } : {}),
					},
				},
			});
			if (result.error !== undefined) {
				throw result.error;
			}
			if (result.response && !result.response.ok) {
				throw new Error(
					`Unable to complete search (HTTP ${result.response.status}).`,
				);
			}
			return {
				data: result.data?.data ?? {
					poems: [],
					users: [],
					hasMoreUsers: false,
				},
				pagination: result.data?.pagination ?? { hasMore: false },
			};
		},
		getNextPageParam: (lastPage) =>
			lastPage.pagination.hasMore ? lastPage.pagination.nextCursor : undefined,
	});

	const languageOptions = buildLanguageOptions(languages);
	const pages = searchQuery.data?.pages ?? [];
	const allPoems = pages.flatMap((page) => page.data.poems ?? []);
	const usersForAll = (pages[0]?.data.users ?? []).slice(0, 5);
	const hasMoreUsers = pages[0]?.data.hasMoreUsers ?? false;
	const allUsers =
		searchType === "users"
			? pages.flatMap((page) => page.data.users ?? [])
			: usersForAll;
	const hasNoResults = allPoems.length === 0 && allUsers.length === 0;

	return (
		<section aria-labelledby="search-heading" className="space-y-6">
			<header className="border-b border-hairline pb-5">
				<p className="text-xs font-semibold uppercase tracking-widest text-accent">
					Multilingual Search
				</p>
				<h1
					id="search-heading"
					className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink"
				>
					Search Qafia
				</h1>
				<p className="mt-2 text-sm leading-relaxed text-muted">
					Find verses, hashtags, and poets across English, Urdu, Turkish,
					Bengali, and Arabic.
				</p>
			</header>

			<form
				onSubmit={handleSubmit}
				className="flex flex-wrap items-center gap-2 rounded-xl border border-hairline bg-surface p-3"
			>
				<label htmlFor="search-page-input" className="sr-only">
					Search poems and poets
				</label>
				<input
					id="search-page-input"
					name="q"
					type="search"
					value={inputValue}
					onChange={(event) => handleInputChange(event.target.value)}
					placeholder="Search poems, #hashtags, or @poets..."
					className="bidi-plaintext min-h-11 min-w-0 flex-1 rounded-lg border border-hairline bg-subtle px-3.5 py-2 text-sm text-ink placeholder:text-muted focus:border-accent focus:outline-none"
				/>
				<button
					type="submit"
					className="inline-flex min-h-11 shrink-0 items-center justify-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
				>
					Search
				</button>
			</form>

			<div className="space-y-3">
				<div
					role="tablist"
					aria-label="Search scope"
					className="flex flex-wrap items-center gap-2"
				>
					{(
						[
							{ value: "all", label: "All" },
							{ value: "poems", label: "Poems" },
							{ value: "users", label: "Users" },
						] as const
					).map((tab) => {
						const selected = searchType === tab.value;
						return (
							<button
								key={tab.value}
								type="button"
								role="tab"
								aria-selected={selected}
								onClick={() => handleTypeChange(tab.value)}
								className={[
									"inline-flex min-h-11 items-center rounded-lg border px-4 py-2 text-xs font-medium transition-colors",
									selected
										? "border-accent bg-subtle text-accent"
										: "border-hairline bg-surface text-muted hover:text-ink",
								].join(" ")}
							>
								{tab.label}
							</button>
						);
					})}
				</div>

				<fieldset
					aria-label="Filter search by language"
					className="flex flex-wrap items-center gap-2 border-0 p-0"
				>
					<button
						type="button"
						aria-pressed={languageFilter === ""}
						onClick={() => handleLanguageChange("")}
						className={[
							"min-h-11 rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors",
							languageFilter === ""
								? "border-accent bg-subtle text-accent"
								: "border-hairline bg-surface text-muted hover:text-ink",
						].join(" ")}
					>
						All languages
					</button>
					{languageOptions.map((opt) => {
						const active = languageFilter === opt.code;
						return (
							<button
								key={opt.code}
								type="button"
								lang={opt.code}
								dir={opt.direction}
								aria-pressed={active}
								onClick={() => handleLanguageChange(opt.code)}
								className={[
									"bidi-plaintext inline-flex min-h-11 items-center gap-1.5 rounded-full border px-3.5 py-1.5 text-xs font-medium transition-colors",
									active
										? "border-accent bg-subtle text-accent"
										: "border-hairline bg-surface text-muted hover:text-ink",
								].join(" ")}
							>
								<span>{opt.nativeName}</span>
							</button>
						);
					})}
				</fieldset>
			</div>

			{activeQuery.length === 0 ? (
				<div className="rounded-xl border border-hairline bg-surface p-6">
					<p className="text-sm font-medium text-ink">
						Enter a phrase, word, hashtag, or poet username to search.
					</p>
					<p className="mt-1 text-xs text-muted">
						Diacritic-insensitive search works across English, Urdu, Turkish,
						Bengali, and Arabic.
					</p>
				</div>
			) : searchQuery.isPending ? (
				<div
					aria-busy="true"
					aria-label="Searching Qafia"
					className="space-y-4"
				>
					{SEARCH_SKELETON_KEYS.map((key) => (
						<div
							key={key}
							className="h-36 animate-pulse rounded-xl border border-hairline bg-surface"
						/>
					))}
				</div>
			) : searchQuery.isError ? (
				<div
					role="alert"
					className="rounded-xl border border-danger/30 bg-surface p-6"
				>
					<h2 className="text-base font-semibold text-danger">Search failed</h2>
					<p className="mt-1.5 text-sm text-muted">
						{extractApiErrorMessage(
							searchQuery.error,
							"Unable to complete search right now. Please try again.",
						)}
					</p>
					<button
						type="button"
						onClick={() => void searchQuery.refetch()}
						disabled={searchQuery.isFetching}
						className="mt-4 inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90 disabled:opacity-60"
					>
						{searchQuery.isFetching ? "Retrying..." : "Retry"}
					</button>
				</div>
			) : hasNoResults ? (
				<div className="rounded-xl border border-hairline bg-surface p-6">
					<p className="text-sm font-medium text-ink">
						No results found for “{activeQuery}”.
					</p>
					<p className="mt-1 text-xs text-muted">
						Try a shorter keyword, switch language filters, or browse Explore.
					</p>
					<div className="mt-4 flex flex-wrap gap-2">
						{(languageFilter || searchType !== "all") && (
							<button
								type="button"
								onClick={() =>
									commitSearchParams({
										q: activeQuery,
										type: "all",
										language: "",
									})
								}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent"
							>
								Reset filters
							</button>
						)}
						<Link
							to="/explore"
							className="inline-flex min-h-11 items-center rounded-lg bg-accent px-4 py-2 text-sm font-medium text-surface transition-opacity hover:opacity-90"
						>
							Explore communities
						</Link>
					</div>
				</div>
			) : (
				<div className="space-y-6">
					{(searchType === "all" || searchType === "users") &&
						allUsers.length > 0 && (
							<section
								aria-labelledby="search-users-heading"
								className="space-y-3"
							>
								<div className="flex items-center justify-between gap-2">
									<h2
										id="search-users-heading"
										className="text-xs font-semibold uppercase tracking-wider text-muted"
									>
										Poets
									</h2>
									{searchType === "all" && hasMoreUsers && (
										<button
											type="button"
											onClick={() => handleTypeChange("users")}
											className="inline-flex min-h-11 items-center text-xs font-medium text-accent hover:underline"
										>
											See all poets
										</button>
									)}
								</div>
								<ul className="space-y-3">
									{allUsers.map((writer) => (
										<li key={writer.id}>
											<WriterCard writer={writer} variant="full" />
										</li>
									))}
								</ul>
							</section>
						)}

					{(searchType === "all" || searchType === "poems") &&
						allPoems.length > 0 && (
							<section
								aria-labelledby="search-poems-heading"
								className="space-y-3"
							>
								<h2
									id="search-poems-heading"
									className="text-xs font-semibold uppercase tracking-wider text-muted"
								>
									Poems
								</h2>
								<ul className="space-y-4">
									{allPoems.map((poem) => (
										<li key={poem.id}>
											<PoemCard poem={poem} />
										</li>
									))}
								</ul>
							</section>
						)}

					{searchQuery.hasNextPage && (
						<div className="pt-2">
							<button
								type="button"
								onClick={() => void searchQuery.fetchNextPage()}
								disabled={searchQuery.isFetchingNextPage}
								className="inline-flex min-h-11 items-center rounded-lg border border-hairline bg-subtle px-4 py-2 text-sm font-medium text-ink transition-colors hover:border-accent disabled:opacity-60"
							>
								{searchQuery.isFetchingNextPage
									? "Loading more..."
									: "Load more"}
							</button>
						</div>
					)}
				</div>
			)}
		</section>
	);
}
