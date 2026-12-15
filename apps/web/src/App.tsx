import { BrowserRouter, Route, Routes } from "react-router";
import { AppProviders } from "./app/providers";
import { AppShell } from "./app/shell";
import { LoginPage, RegisterPage } from "./features/auth/AuthEntryPages";
import {
	ForgotPasswordPage,
	ResetPasswordPage,
	VerifyEmailPage,
} from "./features/auth/AuthRecoveryPages";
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
				<Route path="/login" element={<LoginPage />} />
				<Route path="/register" element={<RegisterPage />} />
				<Route path="/forgot-password" element={<ForgotPasswordPage />} />
				<Route path="/reset-password" element={<ResetPasswordPage />} />
				<Route path="/verify-email" element={<VerifyEmailPage />} />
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
