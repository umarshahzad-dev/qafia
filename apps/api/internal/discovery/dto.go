// Package discovery implements ranked For You and Following feeds, Explore and
// hashtag feeds, 24h Redis-cached Trending, Writer Discovery, and 5-language Search.
package discovery

import (
	"time"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
)

// FeedActorDTO represents compact public user attribution inside feed items.
type FeedActorDTO struct {
	ID          uuid.UUID `json:"id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"displayName"`
	AvatarURL   *string   `json:"avatarUrl"`
}

// FollowingFeedItemDTO represents a published poem or repost event in the Following feed.
type FollowingFeedItemDTO struct {
	Type       string        `json:"type" enum:"poem,repost"`
	ActivityAt time.Time     `json:"activityAt"`
	RepostedBy *FeedActorDTO `json:"repostedBy,omitempty"`
	Poem       poems.PoemDTO `json:"poem"`
}

// WriterSummaryDTO represents a discoverable or searched poet summary.
type WriterSummaryDTO struct {
	ID                uuid.UUID `json:"id"`
	Username          string    `json:"username"`
	DisplayName       string    `json:"displayName"`
	AvatarURL         *string   `json:"avatarUrl"`
	Bio               string    `json:"bio"`
	PrimaryLanguage   string    `json:"primaryLanguage"`
	SelectedLanguages []string  `json:"selectedLanguages"`
	PoemsCount        int32     `json:"poemsCount"`
	FollowersCount    int32     `json:"followersCount"`
	IsFollowing       bool      `json:"isFollowing"`
}

// TrendingHashtagDTO represents a 24-hour trending hashtag entry.
type TrendingHashtagDTO struct {
	NormalizedTag   string `json:"normalizedTag"`
	DisplayTag      string `json:"displayTag"`
	PoemCount       int32  `json:"poemCount"`
	EngagementScore int64  `json:"engagementScore"`
}

// TrendingDTO represents the 24-hour trending hashtags and poems payload for a language.
type TrendingDTO struct {
	Language    string               `json:"language"`
	WindowHours int32                `json:"windowHours"`
	ComputedAt  time.Time            `json:"computedAt"`
	Hashtags    []TrendingHashtagDTO `json:"hashtags"`
	Poems       []poems.PoemDTO      `json:"poems"`
}

// SearchResultDTO represents combined or scoped search results across poems and writers.
type SearchResultDTO struct {
	Poems        []poems.PoemDTO    `json:"poems"`
	Users        []WriterSummaryDTO `json:"users"`
	HasMoreUsers bool               `json:"hasMoreUsers"`
}

// PoemListResult bundles a cursor-paginated slice of PoemDTO items.
type PoemListResult struct {
	Items      []poems.PoemDTO
	Pagination platform.PaginationDTO
}

// FollowingListResult bundles a cursor-paginated slice of FollowingFeedItemDTO items.
type FollowingListResult struct {
	Items      []FollowingFeedItemDTO
	Pagination platform.PaginationDTO
}

// WriterListResult bundles a cursor-paginated slice of WriterSummaryDTO items.
type WriterListResult struct {
	Items      []WriterSummaryDTO
	Pagination platform.PaginationDTO
}

// SearchResult bundles SearchResultDTO with cursor pagination metadata.
type SearchResult struct {
	Data       SearchResultDTO
	Pagination platform.PaginationDTO
}

// ForYouInput holds query parameters for GET /api/v1/feeds/for-you.
type ForYouInput struct {
	Language string
	Limit    int
	Cursor   string
}

// FollowingInput holds query parameters for GET /api/v1/feeds/following.
type FollowingInput struct {
	Limit  int
	Cursor string
}

// ExploreInput holds query parameters for GET /api/v1/explore.
type ExploreInput struct {
	Language string
	Hashtag  string
	Sort     string
	Limit    int
	Cursor   string
}

// TrendingInput holds query parameters for GET /api/v1/trending.
type TrendingInput struct {
	Language string
}

// DiscoverWritersInput holds query parameters for GET /api/v1/discover/writers.
type DiscoverWritersInput struct {
	Language string
	Limit    int
	Cursor   string
}

// SearchInput holds query parameters for GET /api/v1/search.
type SearchInput struct {
	Q        string
	Type     string
	Language string
	Limit    int
	Cursor   string
}
