export type PoemDirection = "rtl" | "ltr";

export const SUPPORTED_POEM_LANGUAGES = ["en", "ur", "tr", "bn", "ar"] as const;
export type SupportedPoemLanguage = (typeof SUPPORTED_POEM_LANGUAGES)[number];

export const DEFAULT_LANGUAGE_NAMES: Record<string, string> = {
	en: "English",
	ur: "Urdu",
	tr: "Turkish",
	bn: "Bengali",
	ar: "Arabic",
};

export function poemDirection(language: string): PoemDirection {
	const code = language.trim().toLowerCase();
	return code === "ur" || code === "ar" ? "rtl" : "ltr";
}

export function poemFontClass(language: string): string {
	switch (language.trim().toLowerCase()) {
		case "ur":
			return "lang-ur";
		case "ar":
			return "lang-ar";
		case "bn":
			return "lang-bn";
		default:
			return "lang-ltr";
	}
}

export function poemTitleFontClass(language: string): string {
	const code = language.trim().toLowerCase();
	if (code === "ur" || code === "ar" || code === "bn") {
		return poemFontClass(code);
	}
	return "font-display";
}

export function poemTitleLineHeightRatio(language: string): number {
	switch (language.trim().toLowerCase()) {
		case "ur":
			return 2.1;
		case "ar":
			return 1.7;
		case "bn":
			return 1.6;
		default:
			return 1.3;
	}
}

export function poemCanvasFontFamily(language: string): string {
	switch (language.trim().toLowerCase()) {
		case "ur":
			return '"Noto Nastaliq Urdu", serif';
		case "ar":
			return '"Amiri", serif';
		case "bn":
			return '"Noto Serif Bengali", serif';
		default:
			return '"Newsreader", Georgia, serif';
	}
}

export function poemLineHeightRatio(language: string): number {
	switch (language.trim().toLowerCase()) {
		case "ur":
			return 2.35;
		case "ar":
			return 2.0;
		case "bn":
			return 1.9;
		default:
			return 1.75;
	}
}

export function splitPoemStanzas(content: string): string[] {
	const normalized = content.replace(/\r\n?/g, "\n");
	if (!normalized.trim()) {
		return [];
	}
	return normalized
		.split(/\n[ \t]*\n+/)
		.filter((stanza) => stanza.trim().length > 0);
}

export function getPoemLines(content: string): string[] {
	const normalized = content.replace(/\r\n?/g, "\n");
	if (!normalized) {
		return [];
	}
	return normalized.split("\n");
}

export function getDefaultExcerptRange(
	content: string,
	maxLines = 12,
): { startLine: number; endLine: number } {
	const lines = getPoemLines(content);
	if (lines.length === 0) {
		return { startLine: 1, endLine: 1 };
	}
	if (lines.length <= maxLines) {
		return { startLine: 1, endLine: lines.length };
	}
	const firstBlankIdx = lines.findIndex(
		(line, idx) => idx > 0 && line.trim() === "",
	);
	if (firstBlankIdx > 0 && firstBlankIdx <= maxLines) {
		return { startLine: 1, endLine: firstBlankIdx };
	}
	return { startLine: 1, endLine: Math.min(maxLines, lines.length) };
}

export function getExcerptLines(
	content: string,
	startLine = 1,
	endLine?: number,
	maxLines = 12,
): string[] {
	const lines = getPoemLines(content);
	if (lines.length === 0) {
		return [];
	}
	const safeStart = Math.max(1, Math.min(startLine, lines.length));
	const requestedEnd =
		endLine !== undefined
			? Math.max(safeStart, Math.min(endLine, lines.length))
			: Math.min(safeStart + maxLines - 1, lines.length);
	const cappedEnd = Math.min(requestedEnd, safeStart + maxLines - 1);
	const slice = lines.slice(safeStart - 1, cappedEnd);
	while (slice.length > 0 && slice[slice.length - 1]?.trim() === "") {
		slice.pop();
	}
	return slice;
}

export function formatPoemDate(iso: string | null | undefined): string {
	if (!iso) {
		return "";
	}
	const parsed = new Date(iso);
	if (Number.isNaN(parsed.getTime())) {
		return "";
	}
	return new Intl.DateTimeFormat("en-US", {
		month: "short",
		day: "numeric",
		year: "numeric",
	}).format(parsed);
}

export function withStableKeys(
	items: readonly string[],
): Array<{ key: string; value: string }> {
	const counts = new Map<string, number>();
	return items.map((value) => {
		const seen = (counts.get(value) ?? 0) + 1;
		counts.set(value, seen);
		return { key: `${value}::${seen}`, value };
	});
}
