# Qafia — Deferred Features & Future Parking Lot

> **AI AGENT NOTICE:** DO NOT READ, IMPLEMENT, STUB, OR CREATE SCHEMA FIELDS/ROUTES FOR ANY ITEM IN THIS FILE DURING MVP DEVELOPMENT. This file is solely a human product backlog for post-MVP phases.

## 1. Mobile Applications (Android & iOS)
- **Deferred Scope:** React Native + Expo client (`mobile/`), App Store / Play Store signing, push notifications (FCM/APNs), deep links, staged rollouts, crash reporting, and native complex-script rendering (specifically Urdu Nastaliq layout testing on iOS/Android).
- **Re-entry Condition:** Core Web API (`/api/v1`) and OpenAPI contract are stable and live with active retention.
- **Note:** Existing legacy Expo screens remain archived in `Qafia-legacy/mobile/` for visual reference only.

## 2. Live Poetry Gatherings (Majlis) & Voice Recitations
- **Deferred Scope (Full Majlis):** Scheduled/live gatherings (`SCHEDULED -> LIVE -> ENDED`), WebRTC/SFU audio & camera broadcast (LiveKit/Agora), live chat/reactions over WebSockets, real-time speech-to-text captions, and accumulated transcripts with retention policies.
- **Recommended First Stepping Stone (Post-MVP):** Asynchronous **Voice Recitations** (60–180s compressed Opus/AAC audio clips uploaded via existing S3 presigned pipeline and attached to poems)—delivers spoken poetry across time zones at near-zero cost before committing to WebRTC unit economics.

## 3. Monetization, Paid Boosts & Creator Patronage
- **Deferred Scope:** Boost tiers (24h, 3d, 7d), payment provider integration (Stripe / Apple IAP / Google Play Billing), payment webhooks, idempotency ledger, tax/refund/reconciliation workflows, and boosted feed prioritization.
- **Better Future Revenue Candidates (Validate Willingness to Pay First):**
  - Print-ready PDF / digital chapbook export generated from a user's Collection.
  - Pro Craft subscription (higher AI/prosody quotas, custom card themes, high-bitrate audio recitations).
  - Direct poet tipping / patronage tiers.

## 4. Additional Authentication Providers & Profile Extras
- **Deferred Scope:** Facebook OAuth (Graph API / SDK setup), Apple Sign-In (required only when shipping iOS app), TOTP MFA for admin accounts, and external `publishedWorks` bibliography links on user profiles.

## 5. Full Internationalization (UI Chrome) & Future Languages
- **Deferred Scope:**
  - Full UI chrome translations (menus, buttons, settings, emails) across `ur`, `tr`, `bn`, `ar` plus full RTL UI layout mirroring. (`users.interface_language` is already stored in DB to make this drop-in later.)
  - Additional poetry languages: **Persian (`fa`)**, Hindi (`hi`), Punjabi (`pa`), and others (supported via 1-row insert into `languages` table + normalizer/prosody module).

## 6. Advanced Moderation & Safety Workflows
- **Deferred Scope:** Soft **Mute** (hide user from feeds without severing follow/profile visibility), dedicated `Moderator` role separate from `Admin`, multi-stage escalation state machine (`OPEN -> UNDER_REVIEW -> ESCALATED -> RESOLVED`), user appeals portal, DMCA/copyright formal intake portal, and language-aware automated toxicity filters.

## 7. Dedicated Search Infrastructure & Analytics
- **Deferred Scope:** Migrating search behind `internal/discovery` from PostgreSQL FTS/`pg_trgm` to Typesense/Meilisearch/Elasticsearch if corpus exceeds ~1M+ poems or requires cross-script phonetic transliteration; dedicated product analytics pipeline (PostHog/ClickHouse).

## 8. Explicitly Rejected Feature (Do Not Resurrect Without Evidence)
- **AI Authorship / Authenticity Detector (`Authentic / Low AI / Medium AI / High AI`):** Removed because LLM-based text detectors exhibit high false-positive rates—especially on formal literary registers and non-English scripts (`ur`, `bn`, `tr`, `ar`)—and risk falsely accusing human poets of fraud. Only revisit if backed by peer-reviewed multilingual evaluation showing `< 1%` false-positive rate.