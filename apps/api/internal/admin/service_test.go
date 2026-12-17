package admin_test

import (
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/admin"
)

func TestValidationHelpers(t *testing.T) {
	t.Run("ValidateListReportsInput validates status, limit, and cursor", func(t *testing.T) {
		clean, errResp := admin.ValidateListReportsInput(admin.ListReportsInput{
			Status: "",
			Limit:  20,
		})
		if errResp != nil {
			t.Fatalf("unexpected error: %+v", errResp)
		}
		if clean.Status != admin.ReportStatusOpen || clean.Limit != 20 {
			t.Fatalf("got %+v, want status=open limit=20", clean)
		}

		clean, errResp = admin.ValidateListReportsInput(admin.ListReportsInput{
			Status: "  RESOLVED ",
			Limit:  50,
		})
		if errResp != nil {
			t.Fatalf("unexpected error: %+v", errResp)
		}
		if clean.Status != admin.ReportStatusResolved || clean.Limit != 50 {
			t.Fatalf("got %+v, want status=resolved limit=50", clean)
		}

		if _, errResp := admin.ValidateListReportsInput(admin.ListReportsInput{
			Status: "pending",
			Limit:  20,
		}); errResp == nil || errResp.GetStatus() != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for invalid status, got %+v", errResp)
		}

		if _, errResp := admin.ValidateListReportsInput(admin.ListReportsInput{
			Status: "open",
			Limit:  51,
		}); errResp == nil || errResp.GetStatus() != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for limit>50, got %+v", errResp)
		}

		if _, errResp := admin.ValidateListReportsInput(admin.ListReportsInput{
			Status: "open",
			Limit:  20,
			Cursor: "not-base64!",
		}); errResp == nil || errResp.GetStatus() != http.StatusBadRequest {
			t.Fatalf("expected 400 for malformed cursor, got %+v", errResp)
		}
	})

	t.Run("ValidateResolveReportInput enforces resolution enum and 1..500 trimmed runes", func(t *testing.T) {
		clean, fields := admin.ValidateResolveReportInput(admin.ResolveReportInput{
			Resolution: "  DISMISSED ",
			Reason:     "  Cafe\u0301 duplicate report  ",
		})
		if len(fields) > 0 {
			t.Fatalf("unexpected fields error: %+v", fields)
		}
		if clean.Resolution != admin.ReportStatusDismissed || clean.Reason != "Café duplicate report" {
			t.Fatalf("got %+v", clean)
		}

		if _, fields := admin.ValidateResolveReportInput(admin.ResolveReportInput{
			Resolution: "invalid",
			Reason:     "   ",
		}); len(fields["resolution"]) == 0 || len(fields["reason"]) == 0 {
			t.Fatalf("expected resolution and reason errors, got %+v", fields)
		}

		if _, fields := admin.ValidateResolveReportInput(admin.ResolveReportInput{
			Resolution: "resolved",
			Reason:     strings.Repeat("ش", 500),
		}); len(fields) > 0 {
			t.Fatalf("expected 500 runes to pass, got %+v", fields)
		}

		if _, fields := admin.ValidateResolveReportInput(admin.ResolveReportInput{
			Resolution: "resolved",
			Reason:     strings.Repeat("ش", 501),
		}); len(fields["reason"]) == 0 {
			t.Fatalf("expected 501 runes to fail")
		}
	})

	t.Run("ValidateSetVisibilityInput validates reason and optional reportId", func(t *testing.T) {
		reportID, _ := uuid.NewV7()
		reportStr := reportID.String()
		clean, fields := admin.ValidateSetVisibilityInput(admin.SetVisibilityInput{
			IsHidden: true,
			Reason:   "Violates community safety guidelines",
			ReportID: &reportStr,
		})
		if len(fields) > 0 || !clean.ReportID.Valid || clean.ReportID.UUID != reportID {
			t.Fatalf("unexpected result: (%+v, %+v)", clean, fields)
		}

		empty := "   "
		clean, fields = admin.ValidateSetVisibilityInput(admin.SetVisibilityInput{
			IsHidden: false,
			Reason:   "Reviewed and restored",
			ReportID: &empty,
		})
		if len(fields) > 0 || clean.ReportID.Valid {
			t.Fatalf("expected blank reportId to normalize to NullUUID, got (%+v, %+v)", clean, fields)
		}

		bad := "not-a-uuid"
		if _, fields := admin.ValidateSetVisibilityInput(admin.SetVisibilityInput{
			IsHidden: true,
			Reason:   "Spam",
			ReportID: &bad,
		}); len(fields["reportId"]) == 0 {
			t.Fatalf("expected reportId error for invalid UUID, got %+v", fields)
		}

		nilID := uuid.Nil.String()
		if _, fields := admin.ValidateSetVisibilityInput(admin.SetVisibilityInput{
			IsHidden: true,
			Reason:   "Spam",
			ReportID: &nilID,
		}); len(fields["reportId"]) == 0 {
			t.Fatalf("expected reportId error for nil UUID, got %+v", fields)
		}
	})

	t.Run("ValidateSetUserStatusInput enforces status enum and reason", func(t *testing.T) {
		clean, fields := admin.ValidateSetUserStatusInput(admin.SetUserStatusInput{
			Status: " SUSPENDED ",
			Reason: "Repeated harassment",
		})
		if len(fields) > 0 || clean.Status != admin.UserStatusSuspended {
			t.Fatalf("unexpected result: (%+v, %+v)", clean, fields)
		}

		if _, fields := admin.ValidateSetUserStatusInput(admin.SetUserStatusInput{
			Status: "banned",
			Reason: "",
		}); len(fields["status"]) == 0 || len(fields["reason"]) == 0 {
			t.Fatalf("expected status and reason errors, got %+v", fields)
		}
	})

	t.Run("ValidateListAuditLogsInput checks action and targetType enums", func(t *testing.T) {
		validActions := []string{
			admin.ActionHidePoem, admin.ActionUnhidePoem,
			admin.ActionHideComment, admin.ActionUnhideComment,
			admin.ActionSuspendUser, admin.ActionUnsuspendUser,
			admin.ActionResolveReport, admin.ActionDismissReport,
		}
		for _, act := range validActions {
			clean, errResp := admin.ValidateListAuditLogsInput(admin.ListAuditLogsInput{
				Limit:      20,
				Action:     act,
				TargetType: "poem",
			})
			if errResp != nil || clean.Action != act {
				t.Fatalf("expected action %q to pass, got (%+v, %+v)", act, clean, errResp)
			}
		}

		if _, errResp := admin.ValidateListAuditLogsInput(admin.ListAuditLogsInput{
			Limit:  20,
			Action: "drop_table",
		}); errResp == nil || errResp.GetStatus() != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for invalid action, got %+v", errResp)
		}

		if _, errResp := admin.ValidateListAuditLogsInput(admin.ListAuditLogsInput{
			Limit:      20,
			TargetType: "collection",
		}); errResp == nil || errResp.GetStatus() != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for invalid targetType, got %+v", errResp)
		}
	})

	t.Run("ExcerptContent safely truncates multi-byte UTF-8 and RTL text to <=240 runes", func(t *testing.T) {
		short := "دلِ ناداں تجھے ہوا کیا ہے"
		if got := admin.ExcerptContent(short, 240); got != short {
			t.Fatalf("short excerpt mismatch: got %q", got)
		}

		longRTL := strings.Repeat("ش", 300)
		excerpt := admin.ExcerptContent(longRTL, 240)
		if !utf8.ValidString(excerpt) {
			t.Fatalf("excerpt is not valid UTF-8")
		}
		if rc := utf8.RuneCountInString(excerpt); rc != 240 {
			t.Fatalf("excerpt rune count = %d, want 240", rc)
		}
		if !strings.HasSuffix(excerpt, "…") {
			t.Fatalf("expected ellipsis suffix on truncated excerpt")
		}
	})
}
