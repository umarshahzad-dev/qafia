// Package social implements follow/unfollow, poem likes & reposts, depth-2 comments & comment likes,
// bidirectional user blocks, and safety reporting.
package social

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

const (
	minCommentRunes      = 1
	maxCommentRunes      = 1000
	maxReportDetailRunes = 500
)

// UserSummaryDTO represents a concise public poet summary returned by follower/following lists.
type UserSummaryDTO struct {
	ID              uuid.UUID `json:"id"`
	Username        string    `json:"username"`
	DisplayName     string    `json:"displayName"`
	AvatarURL       *string   `json:"avatarUrl"`
	Bio             string    `json:"bio"`
	PrimaryLanguage string    `json:"primaryLanguage"`
	IsFollowing     bool      `json:"isFollowing"`
}

// FollowStateDTO represents the state returned after following or unfollowing a user.
type FollowStateDTO struct {
	Following      bool  `json:"following"`
	FollowersCount int32 `json:"followersCount"`
}

// LikeStateDTO represents the state returned after liking or unliking a poem or comment.
type LikeStateDTO struct {
	Liked      bool  `json:"liked"`
	LikesCount int32 `json:"likesCount"`
}

// RepostStateDTO represents the state returned after reposting or unreposting a poem.
type RepostStateDTO struct {
	Reposted     bool  `json:"reposted"`
	RepostsCount int32 `json:"repostsCount"`
}

// BlockStateDTO represents the state returned after blocking or unblocking a user.
type BlockStateDTO struct {
	Blocked bool `json:"blocked"`
}

// BlockedUserDTO represents a user entry in the authenticated user's block list.
type BlockedUserDTO struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	AvatarURL   *string   `json:"avatarUrl"`
	BlockedAt   time.Time `json:"blockedAt"`
}

// CommentUserDTO represents compact user attribution inside a comment.
type CommentUserDTO struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	AvatarURL   *string   `json:"avatarUrl"`
}

// CommentDTO represents a top-level comment or depth-2 reply.
type CommentDTO struct {
	ID              uuid.UUID       `json:"id"`
	PoemID          uuid.UUID       `json:"poemId"`
	Author          *CommentUserDTO `json:"author"`
	ParentID        *uuid.UUID      `json:"parentId"`
	ReplyToUser     *CommentUserDTO `json:"replyToUser"`
	Content         string          `json:"content"`
	IsDeletedAuthor bool            `json:"isDeletedAuthor"`
	LikesCount      int32           `json:"likesCount"`
	RepliesCount    int32           `json:"repliesCount"`
	IsLiked         bool            `json:"isLiked"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
}

// ReportDTO represents a submitted safety report.
type ReportDTO struct {
	ID         uuid.UUID `json:"id"`
	TargetType string    `json:"targetType" enum:"poem,comment,user"`
	TargetID   uuid.UUID `json:"targetId"`
	Reason     string    `json:"reason" enum:"spam,harassment,hate_speech,copyright,impersonation,other"`
	Details    string    `json:"details"`
	Status     string    `json:"status" enum:"open,resolved,dismissed"`
	CreatedAt  time.Time `json:"createdAt"`
}

// UserSummaryListResult bundles a cursor-paginated list of UserSummaryDTO items.
type UserSummaryListResult struct {
	Items      []UserSummaryDTO
	Pagination platform.PaginationDTO
}

// BlockedUserListResult bundles a cursor-paginated list of BlockedUserDTO items.
type BlockedUserListResult struct {
	Items      []BlockedUserDTO
	Pagination platform.PaginationDTO
}

// CommentListResult bundles a cursor-paginated list of CommentDTO items.
type CommentListResult struct {
	Items      []CommentDTO
	Pagination platform.PaginationDTO
}

// ListInput holds standard cursor pagination query parameters.
type ListInput struct {
	Limit  int
	Cursor string
}

// CreateCommentInput holds raw input for POST /api/v1/poems/{poemId}/comments.
type CreateCommentInput struct {
	Content  string
	ParentID *string
}

// CleanCreateCommentInput holds validated, normalized input for comment creation.
type CleanCreateCommentInput struct {
	Content  string
	ParentID uuid.NullUUID
}

// CreateReportInput holds raw input for POST /api/v1/reports.
type CreateReportInput struct {
	TargetType string
	TargetID   string
	Reason     string
	Details    string
}

// CleanCreateReportInput holds validated, normalized input for report creation.
type CleanCreateReportInput struct {
	TargetType string
	TargetID   uuid.UUID
	Reason     string
	Details    string
}

// ValidateCommentContent normalizes NFC, trims whitespace, and checks 1..1000 rune length.
func ValidateCommentContent(raw string) (string, map[string][]string) {
	clean := strings.TrimSpace(textnorm.NormalizeNFC(raw))
	rc := utf8.RuneCountInString(clean)
	if rc < minCommentRunes || rc > maxCommentRunes {
		return "", map[string][]string{
			"content": {"Must be between 1 and 1000 characters."},
		}
	}
	return clean, nil
}

// ValidateCreateCommentInput validates comment content and optional parentId UUID.
func ValidateCreateCommentInput(in CreateCommentInput) (CleanCreateCommentInput, map[string][]string) {
	fields := make(map[string][]string)

	content, contentFields := ValidateCommentContent(in.Content)
	for k, v := range contentFields {
		fields[k] = append(fields[k], v...)
	}

	var parentID uuid.NullUUID
	if in.ParentID != nil {
		trimmed := strings.TrimSpace(*in.ParentID)
		if trimmed != "" {
			parsed, err := uuid.Parse(trimmed)
			if err != nil || parsed == uuid.Nil {
				fields["parentId"] = append(fields["parentId"], "Must be a valid UUID.")
			} else {
				parentID = uuid.NullUUID{UUID: parsed, Valid: true}
			}
		}
	}

	if len(fields) > 0 {
		return CleanCreateCommentInput{}, fields
	}
	return CleanCreateCommentInput{
		Content:  content,
		ParentID: parentID,
	}, nil
}

// ValidateCreateReportInput validates report targetType, targetId, reason, and details.
func ValidateCreateReportInput(in CreateReportInput) (CleanCreateReportInput, map[string][]string) {
	fields := make(map[string][]string)

	targetType := strings.ToLower(strings.TrimSpace(in.TargetType))
	switch targetType {
	case "poem", "comment", "user":
	default:
		fields["targetType"] = append(fields["targetType"], "Must be poem, comment, or user.")
	}

	var targetID uuid.UUID
	rawID := strings.TrimSpace(in.TargetID)
	parsedID, err := uuid.Parse(rawID)
	if err != nil || parsedID == uuid.Nil {
		fields["targetId"] = append(fields["targetId"], "Must be a valid UUID.")
	} else {
		targetID = parsedID
	}

	reason := strings.ToLower(strings.TrimSpace(in.Reason))
	switch reason {
	case "spam", "harassment", "hate_speech", "copyright", "impersonation", "other":
	default:
		fields["reason"] = append(fields["reason"], "Must be one of spam, harassment, hate_speech, copyright, impersonation, or other.")
	}

	details := strings.TrimSpace(textnorm.NormalizeNFC(in.Details))
	if utf8.RuneCountInString(details) > maxReportDetailRunes {
		fields["details"] = append(fields["details"], "Must be at most 500 characters.")
	}

	if len(fields) > 0 {
		return CleanCreateReportInput{}, fields
	}
	return CleanCreateReportInput{
		TargetType: targetType,
		TargetID:   targetID,
		Reason:     reason,
		Details:    details,
	}, nil
}
