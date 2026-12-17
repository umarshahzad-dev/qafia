import {
	type ApiClient,
	type Session,
	createApiClient,
} from "@qafia/api-client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
	type ReactNode,
	createContext,
	useCallback,
	useContext,
	useEffect,
	useMemo,
	useState,
} from "react";
import { AuthProvider } from "./auth";
import { SSEProvider } from "./sse";

export type ThemePreference = "light" | "dark" | "system";
export type ResolvedTheme = "light" | "dark";

export const THEME_STORAGE_KEY = "qafia:theme";

interface ThemeContextValue {
	theme: ThemePreference;
	resolvedTheme: ResolvedTheme;
	setTheme: (next: ThemePreference) => void;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);
const ApiClientContext = createContext<ApiClient | null>(null);

function isThemePreference(value: string | null): value is ThemePreference {
	return value === "light" || value === "dark" || value === "system";
}

function readStoredTheme(): ThemePreference {
	if (typeof window === "undefined") {
		return "system";
	}
	try {
		const raw = window.localStorage.getItem(THEME_STORAGE_KEY);
		return isThemePreference(raw) ? raw : "system";
	} catch {
		return "system";
	}
}

function getSystemTheme(): ResolvedTheme {
	if (
		typeof window !== "undefined" &&
		typeof window.matchMedia === "function" &&
		window.matchMedia("(prefers-color-scheme: dark)").matches
	) {
		return "dark";
	}
	return "light";
}

export function ThemeProvider({ children }: { children: ReactNode }) {
	const [theme, setThemeState] = useState<ThemePreference>(() =>
		readStoredTheme(),
	);
	const [systemTheme, setSystemTheme] = useState<ResolvedTheme>(() =>
		getSystemTheme(),
	);

	useEffect(() => {
		if (
			typeof window === "undefined" ||
			typeof window.matchMedia !== "function"
		) {
			return;
		}
		const media = window.matchMedia("(prefers-color-scheme: dark)");
		const handleChange = (event: MediaQueryListEvent) => {
			setSystemTheme(event.matches ? "dark" : "light");
		};
		setSystemTheme(media.matches ? "dark" : "light");
		media.addEventListener("change", handleChange);
		return () => media.removeEventListener("change", handleChange);
	}, []);

	const resolvedTheme: ResolvedTheme = theme === "system" ? systemTheme : theme;

	useEffect(() => {
		if (typeof document !== "undefined") {
			document.documentElement.dataset.theme = resolvedTheme;
		}
	}, [resolvedTheme]);

	const setTheme = useCallback((next: ThemePreference) => {
		setThemeState(next);
		if (typeof window !== "undefined") {
			try {
				window.localStorage.setItem(THEME_STORAGE_KEY, next);
			} catch {
				// Ignore storage errors in restricted browsing contexts.
			}
		}
	}, []);

	const value = useMemo<ThemeContextValue>(
		() => ({ theme, resolvedTheme, setTheme }),
		[theme, resolvedTheme, setTheme],
	);

	return (
		<ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>
	);
}

export function useTheme(): ThemeContextValue {
	const ctx = useContext(ThemeContext);
	if (!ctx) {
		throw new Error("useTheme must be used within ThemeProvider");
	}
	return ctx;
}

export function useApiClient(): ApiClient {
	const ctx = useContext(ApiClientContext);
	if (!ctx) {
		throw new Error("useApiClient must be used within AppProviders");
	}
	return ctx;
}

function createDefaultQueryClient(): QueryClient {
	return new QueryClient({
		defaultOptions: {
			queries: {
				retry: false,
				refetchOnWindowFocus: false,
			},
		},
	});
}

export interface AppProvidersProps {
	children: ReactNode;
	queryClient?: QueryClient;
	apiClient?: ApiClient;
	initialSession?: Session | null;
	skipInitialRefresh?: boolean;
	disableSSE?: boolean;
	apiBaseUrl?: string;
}

export function AppProviders({
	children,
	queryClient,
	apiClient,
	initialSession,
	skipInitialRefresh = false,
	disableSSE = false,
	apiBaseUrl,
}: AppProvidersProps) {
	const [defaultQueryClient] = useState(createDefaultQueryClient);
	const resolvedQueryClient = queryClient ?? defaultQueryClient;

	const resolvedApiClient = useMemo(
		() =>
			apiClient ??
			createApiClient(
				apiBaseUrl ??
					import.meta.env.VITE_API_BASE_URL ??
					"http://localhost:8080/api/v1",
				{ credentials: "include" },
			),
		[apiClient, apiBaseUrl],
	);

	return (
		<ThemeProvider>
			<QueryClientProvider client={resolvedQueryClient}>
				<ApiClientContext.Provider value={resolvedApiClient}>
					<AuthProvider
						initialSession={initialSession}
						skipInitialRefresh={skipInitialRefresh}
					>
						<SSEProvider disableSSE={disableSSE} apiBaseUrl={apiBaseUrl}>
							{children}
						</SSEProvider>
					</AuthProvider>
				</ApiClientContext.Provider>
			</QueryClientProvider>
		</ThemeProvider>
	);
}
