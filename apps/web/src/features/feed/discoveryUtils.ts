import type { Language } from "@qafia/api-client";
import {
	DEFAULT_LANGUAGE_NAMES,
	SUPPORTED_POEM_LANGUAGES,
	type SupportedPoemLanguage,
	poemDirection,
} from "../../shared/poetry";

const FALLBACK_NATIVE_NAMES: Record<SupportedPoemLanguage, string> = {
	en: "English",
	ur: "اردو",
	tr: "Türkçe",
	bn: "বাংলা",
	ar: "العربية",
};

export interface DiscoveryLanguageOption {
	code: SupportedPoemLanguage;
	name: string;
	nativeName: string;
	direction: "ltr" | "rtl";
}

export function isSupportedLanguageCode(
	value: string | null | undefined,
): value is SupportedPoemLanguage {
	if (!value) {
		return false;
	}
	const normalized = value.trim().toLowerCase();
	return (SUPPORTED_POEM_LANGUAGES as readonly string[]).includes(normalized);
}

export function normalizeSupportedLanguageCode(
	value: string | null | undefined,
): SupportedPoemLanguage | null {
	if (!value) {
		return null;
	}
	const normalized = value.trim().toLowerCase();
	return isSupportedLanguageCode(normalized) ? normalized : null;
}

export function buildLanguageOptions(
	languages?: readonly Language[],
): DiscoveryLanguageOption[] {
	if (languages && languages.length > 0) {
		const valid = languages.filter(
			(item): item is Language & { code: SupportedPoemLanguage } =>
				isSupportedLanguageCode(item.code),
		);
		if (valid.length > 0) {
			return valid.map((item) => ({
				code: item.code.toLowerCase() as SupportedPoemLanguage,
				name: item.name,
				nativeName: item.nativeName,
				direction: item.direction === "rtl" ? "rtl" : "ltr",
			}));
		}
	}

	return SUPPORTED_POEM_LANGUAGES.map((code) => ({
		code,
		name: DEFAULT_LANGUAGE_NAMES[code] ?? code.toUpperCase(),
		nativeName: FALLBACK_NATIVE_NAMES[code],
		direction: poemDirection(code),
	}));
}

export function languageDisplayName(
	code: string,
	languages?: readonly Language[],
): string {
	const normalized = code.trim().toLowerCase();
	const found = languages?.find(
		(item) => item.code.trim().toLowerCase() === normalized,
	);
	if (found) {
		return found.name;
	}
	return DEFAULT_LANGUAGE_NAMES[normalized] ?? normalized.toUpperCase();
}

export function resolveActiveDiscoveryLanguage({
	routeLang,
	searchLang,
	userPrimaryLang,
}: {
	routeLang?: string | null;
	searchLang?: string | null;
	userPrimaryLang?: string | null;
}): SupportedPoemLanguage {
	return (
		normalizeSupportedLanguageCode(routeLang) ??
		normalizeSupportedLanguageCode(searchLang) ??
		normalizeSupportedLanguageCode(userPrimaryLang) ??
		"en"
	);
}

export function getPoemExcerpt(
	content: string,
	maxLines = 6,
	maxChars = 420,
): { text: string; truncated: boolean } {
	const normalized = content.replace(/\r\n?/g, "\n");
	const lines = normalized.split("\n");
	if (lines.length <= maxLines && normalized.length <= maxChars) {
		return { text: normalized, truncated: false };
	}
	const clippedLines = lines.slice(0, maxLines).join("\n");
	const text =
		clippedLines.length > maxChars
			? `${clippedLines.slice(0, maxChars).trimEnd()}…`
			: `${clippedLines}\n…`;
	return { text, truncated: true };
}
