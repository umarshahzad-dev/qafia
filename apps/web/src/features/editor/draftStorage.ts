import type { PoemDirection } from "../../shared/poetry";

export interface DraftBackup {
	title: string;
	content: string;
	language: string;
	secondaryLanguages: string[];
	hashtags: string[];
	dirOverride: PoemDirection | null;
	savedAt: string;
}

export function draftStorageKey(poemId?: string): string {
	const trimmed = poemId?.trim();
	return trimmed ? `qafia:draft:${trimmed}` : "qafia:draft:new";
}

export function readDraftBackup(poemId?: string): DraftBackup | null {
	if (typeof window === "undefined") {
		return null;
	}
	try {
		const raw = window.sessionStorage.getItem(draftStorageKey(poemId));
		if (!raw) {
			return null;
		}
		const parsed = JSON.parse(raw) as Partial<DraftBackup>;
		if (
			typeof parsed.title !== "string" ||
			typeof parsed.content !== "string" ||
			typeof parsed.language !== "string"
		) {
			return null;
		}
		return {
			title: parsed.title,
			content: parsed.content,
			language: parsed.language,
			secondaryLanguages: Array.isArray(parsed.secondaryLanguages)
				? parsed.secondaryLanguages.filter(
						(item): item is string => typeof item === "string",
					)
				: [],
			hashtags: Array.isArray(parsed.hashtags)
				? parsed.hashtags.filter(
						(item): item is string => typeof item === "string",
					)
				: [],
			dirOverride:
				parsed.dirOverride === "rtl" || parsed.dirOverride === "ltr"
					? parsed.dirOverride
					: null,
			savedAt: typeof parsed.savedAt === "string" ? parsed.savedAt : "",
		};
	} catch {
		return null;
	}
}

export function writeDraftBackup(
	poemId: string | undefined,
	backup: Omit<DraftBackup, "savedAt">,
): void {
	if (typeof window === "undefined") {
		return;
	}
	try {
		const payload: DraftBackup = {
			...backup,
			savedAt: new Date().toISOString(),
		};
		window.sessionStorage.setItem(
			draftStorageKey(poemId),
			JSON.stringify(payload),
		);
	} catch {
		// Ignore storage quota or private-mode restrictions.
	}
}

export function clearDraftBackup(poemId?: string): void {
	if (typeof window === "undefined") {
		return;
	}
	try {
		window.sessionStorage.removeItem(draftStorageKey(poemId));
	} catch {
		// Ignore unavailable sessionStorage.
	}
}

export function draftDiffersFromSnapshot(
	backup: DraftBackup,
	baseline: {
		title: string;
		content: string;
		language: string;
		secondaryLanguages: string[];
		hashtags: string[];
	},
): boolean {
	if (
		backup.title !== baseline.title ||
		backup.content !== baseline.content ||
		backup.language !== baseline.language
	) {
		return true;
	}
	if (
		backup.secondaryLanguages.join(",") !==
		baseline.secondaryLanguages.join(",")
	) {
		return true;
	}
	if (backup.hashtags.join(",") !== baseline.hashtags.join(",")) {
		return true;
	}
	return false;
}
