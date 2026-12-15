import { BrowserRouter, Route, Routes } from "react-router";
import { AppProviders } from "./app/providers";
import { AppShell } from "./app/shell";
import { HomePage } from "./features/home/HomePage";
import {
	NotFoundPage,
	PrivacyPage,
	TermsPage,
} from "./features/legal/LegalPages";

export function AppRoutes() {
	return (
		<Routes>
			<Route element={<AppShell />}>
				<Route path="/" element={<HomePage />} />
				<Route path="/terms" element={<TermsPage />} />
				<Route path="/privacy" element={<PrivacyPage />} />
				<Route path="*" element={<NotFoundPage />} />
			</Route>
		</Routes>
	);
}

export function App() {
	return (
		<AppProviders>
			<BrowserRouter>
				<AppRoutes />
			</BrowserRouter>
		</AppProviders>
	);
}
