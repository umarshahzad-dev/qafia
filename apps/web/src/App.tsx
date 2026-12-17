import { BrowserRouter, Route, Routes } from "react-router";
import { RequireAdmin, RequireAuth } from "./app/auth";
import { AppProviders } from "./app/providers";
import { AppShell } from "./app/shell";
import { AdminReportsPage } from "./features/admin/AdminReportsPage";
import { LoginPage, RegisterPage } from "./features/auth/AuthEntryPages";
import {
	ForgotPasswordPage,
	ResetPasswordPage,
	VerifyEmailPage,
} from "./features/auth/AuthRecoveryPages";
import { CollectionPage } from "./features/collections/CollectionPage";
import { WritePoemPage } from "./features/editor/WritePoemPage";
import { ExplorePage } from "./features/feed/ExplorePage";
import { HomePage } from "./features/home/HomePage";
import {
	NotFoundPage,
	PrivacyPage,
	TermsPage,
} from "./features/legal/LegalPages";
import { NotificationsPage } from "./features/notifications/NotificationsPage";
import { PoemReaderPage } from "./features/poem/PoemReaderPage";
import { ProfilePage } from "./features/profile/ProfilePage";
import { SearchPage } from "./features/search/SearchPage";
import { SettingsPage } from "./features/settings/SettingsPage";

export function AppRoutes() {
	return (
		<Routes>
			<Route element={<AppShell />}>
				<Route path="/" element={<HomePage />} />
				<Route path="/explore" element={<ExplorePage />} />
				<Route path="/explore/:lang" element={<ExplorePage />} />
				<Route path="/search" element={<SearchPage />} />
				<Route path="/login" element={<LoginPage />} />
				<Route path="/register" element={<RegisterPage />} />
				<Route path="/forgot-password" element={<ForgotPasswordPage />} />
				<Route path="/reset-password" element={<ResetPasswordPage />} />
				<Route path="/verify-email" element={<VerifyEmailPage />} />
				<Route path="/u/:username" element={<ProfilePage />} />
				<Route path="/p/:poemId" element={<PoemReaderPage />} />
				<Route
					path="/write"
					element={
						<RequireAuth>
							<WritePoemPage />
						</RequireAuth>
					}
				/>
				<Route
					path="/write/:poemId"
					element={
						<RequireAuth>
							<WritePoemPage />
						</RequireAuth>
					}
				/>
				<Route path="/collections/:collectionId" element={<CollectionPage />} />
				<Route
					path="/settings"
					element={
						<RequireAuth>
							<SettingsPage />
						</RequireAuth>
					}
				/>
				<Route
					path="/notifications"
					element={
						<RequireAuth>
							<NotificationsPage />
						</RequireAuth>
					}
				/>
				<Route
					path="/admin/reports"
					element={
						<RequireAdmin>
							<AdminReportsPage />
						</RequireAdmin>
					}
				/>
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
