package poems

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/auth"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/db"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/platform"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/textnorm"
)

const (
	minCollectionNameRunes = 1
	maxCollectionNameRunes = 80
	maxCollectionDescRunes = 300
	maxCollectionsPerUser  = 50
)

// CollectionOwnerDTO represents public owner metadata embedded inside a collection response.
type CollectionOwnerDTO struct {
	ID              uuid.UUID `json:"id"`
	Username        string    `json:"username"`
	DisplayName     string    `json:"displayName"`
	AvatarURL       *string   `json:"avatarUrl"`
	PrimaryLanguage string    `json:"primaryLanguage"`
	IsFollowing     bool      `json:"isFollowing"`
}

// CollectionDTO represents a poetry chapbook / collection resource.
type CollectionDTO struct {
	ID          uuid.UUID          `json:"id"`
	Owner       CollectionOwnerDTO `json:"owner"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	IsPublic    bool               `json:"isPublic"`
	PoemsCount  int32              `json:"poemsCount"`
	CreatedAt   time.Time          `json:"createdAt"`
	UpdatedAt   time.Time          `json:"updatedAt"`
}

// CollectionDetailDTO bundles collection metadata with its visible poems.
type CollectionDetailDTO struct {
	Collection CollectionDTO `json:"collection"`
	Poems      []PoemDTO     `json:"poems"`
}

// CollectionListResult bundles a cursor-paginated list of collections.
type CollectionListResult struct {
	Items      []CollectionDTO
	Pagination PaginationDTO
}

// CollectionDetailResult bundles a collection detail response with poem pagination.
type CollectionDetailResult struct {
	Data       CollectionDetailDTO
	Pagination PaginationDTO
}

// CollectionPoemStatusDTO represents the membership state after adding or removing a poem.
type CollectionPoemStatusDTO struct {
	CollectionID uuid.UUID `json:"collectionId"`
	PoemID       uuid.UUID `json:"poemId"`
	InCollection bool      `json:"inCollection"`
	PoemsCount   int32     `json:"poemsCount"`
}

// CreateCollectionInput holds raw fields for POST /api/v1/collections.
type CreateCollectionInput struct {
	Name        string
	Description string
	IsPublic    *bool
}

// CleanCreateCollectionInput holds normalized, validated fields for collection creation.
type CleanCreateCollectionInput struct {
	Name        string
	Description string
	IsPublic    bool
}

// UpdateCollectionInput holds optional partial update fields for PATCH /api/v1/collections/{collectionId}.
type UpdateCollectionInput struct {
	Name        *string
	Description *string
	IsPublic    *bool
}

// CleanUpdateCollectionInput holds normalized, validated partial update fields.
type CleanUpdateCollectionInput struct {
	Name        *string
	Description *string
	IsPublic    *bool
}

// ListCollectionsInput holds pagination query parameters for collection endpoints.
type ListCollectionsInput struct {
	Limit  int
	Cursor string
}

// ValidateCreateCollectionInput normalizes and validates fields for POST /api/v1/collections.
func ValidateCreateCollectionInput(in CreateCollectionInput) (CleanCreateCollectionInput, map[string][]string) {
	fields := make(map[string][]string)

	name := strings.TrimSpace(textnorm.NormalizeNFC(in.Name))
	nameRunes := utf8.RuneCountInString(name)
	if nameRunes < minCollectionNameRunes || nameRunes > maxCollectionNameRunes {
		fields["name"] = append(fields["name"], "Must be between 1 and 80 characters.")
	}

	desc := strings.TrimSpace(textnorm.NormalizeNFC(in.Description))
	if utf8.RuneCountInString(desc) > maxCollectionDescRunes {
		fields["description"] = append(fields["description"], "Must be at most 300 characters.")
	}

	if len(fields) > 0 {
		return CleanCreateCollectionInput{}, fields
	}

	isPublic := true
	if in.IsPublic != nil {
		isPublic = *in.IsPublic
	}

	return CleanCreateCollectionInput{
		Name:        name,
		Description: desc,
		IsPublic:    isPublic,
	}, nil
}

// ValidateUpdateCollectionInput normalizes and validates partial update fields for PATCH /api/v1/collections/{collectionId}.
func ValidateUpdateCollectionInput(in UpdateCollectionInput) (CleanUpdateCollectionInput, map[string][]string) {
	fields := make(map[string][]string)
	var clean CleanUpdateCollectionInput

	if in.Name == nil && in.Description == nil && in.IsPublic == nil {
		fields["body"] = []string{"At least one of name, description, or isPublic must be provided."}
		return CleanUpdateCollectionInput{}, fields
	}

	if in.Name != nil {
		name := strings.TrimSpace(textnorm.NormalizeNFC(*in.Name))
		nameRunes := utf8.RuneCountInString(name)
		if nameRunes < minCollectionNameRunes || nameRunes > maxCollectionNameRunes {
			fields["name"] = append(fields["name"], "Must be between 1 and 80 characters.")
		} else {
			clean.Name = &name
		}
	}

	if in.Description != nil {
		desc := strings.TrimSpace(textnorm.NormalizeNFC(*in.Description))
		if utf8.RuneCountInString(desc) > maxCollectionDescRunes {
			fields["description"] = append(fields["description"], "Must be at most 300 characters.")
		} else {
			clean.Description = &desc
		}
	}

	if in.IsPublic != nil {
		val := *in.IsPublic
		clean.IsPublic = &val
	}

	if len(fields) > 0 {
		return CleanUpdateCollectionInput{}, fields
	}
	return clean, nil
}

// CreateCollection creates a chapbook for a verified user, enforcing the 50-collection cap under a row lock.
func (s *Service) CreateCollection(ctx context.Context, principal auth.Principal, in CreateCollectionInput) (CollectionDTO, *platform.ErrorResponse) {
	if !principal.EmailVerified {
		return CollectionDTO{}, platform.Forbidden(platform.CodeEmailNotVerified, "Please verify your email address before creating a collection.")
	}

	clean, fields := ValidateCreateCollectionInput(in)
	if len(fields) > 0 {
		return CollectionDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return CollectionDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	collectionID, err := uuid.NewV7()
	if err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("generate collection id: %w", err))
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("begin create collection tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	userRow, err := qtx.LockUserForCollectionCreate(ctx, principal.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CollectionDTO{}, platform.Unauthorized(platform.CodeUnauthenticated, "Authentication required.")
	}
	if err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("lock user %s for collection create: %w", principal.UserID, err))
	}
	if userRow.Status != "active" {
		return CollectionDTO{}, platform.Forbidden(platform.CodeAccountSuspended, "Account is suspended.")
	}
	if !userRow.EmailVerified {
		return CollectionDTO{}, platform.Forbidden(platform.CodeEmailNotVerified, "Please verify your email address before creating a collection.")
	}

	existingCount, err := qtx.CountUserCollections(ctx, principal.UserID)
	if err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("count collections for user %s: %w", principal.UserID, err))
	}
	if existingCount >= maxCollectionsPerUser {
		return CollectionDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"collections": {"You can create at most 50 collections."},
		})
	}

	if _, err := qtx.CreateCollection(ctx, db.CreateCollectionParams{
		ID:          collectionID,
		OwnerID:     principal.UserID,
		Name:        clean.Name,
		Description: clean.Description,
		IsPublic:    clean.IsPublic,
	}); err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("insert collection: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("commit create collection tx: %w", err))
	}

	return s.loadCollectionDTO(ctx, collectionID, uuid.NullUUID{UUID: principal.UserID, Valid: true})
}

// ListUserCollections returns a cursor-paginated list of a user's collections.
// Owners see both public and private collections; guests and other viewers see public only.
func (s *Service) ListUserCollections(ctx context.Context, username string, viewerID uuid.NullUUID, in ListCollectionsInput) (CollectionListResult, *platform.ErrorResponse) {
	limit, errResp := ValidatePageLimit(in.Limit)
	if errResp != nil {
		return CollectionListResult{}, errResp
	}

	cursor, errResp := DecodeCursor(in.Cursor)
	if errResp != nil {
		return CollectionListResult{}, errResp
	}

	if s.queries == nil {
		return CollectionListResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	normalizedUsername := strings.ToLower(strings.TrimSpace(username))
	if normalizedUsername == "" {
		return CollectionListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	profile, err := s.queries.GetPublicProfileByUsername(ctx, db.GetPublicProfileByUsernameParams{
		ViewerID: viewerID,
		Username: normalizedUsername,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CollectionListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}
	if err != nil {
		return CollectionListResult{}, platform.Internal(fmt.Errorf("lookup user %q for collections: %w", normalizedUsername, err))
	}
	if profile.IsBlocked {
		return CollectionListResult{}, platform.NotFound(platform.CodeNotFound, "User not found.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	includePrivate := viewerID.Valid && viewerID.UUID == profile.ID
	rows, err := s.queries.ListUserCollections(ctx, db.ListUserCollectionsParams{
		OwnerID:        profile.ID,
		IncludePrivate: includePrivate,
		CursorTs:       cursorTS,
		CursorID:       cursorID,
		PageLimit:      limit + 1,
	})
	if err != nil {
		return CollectionListResult{}, platform.Internal(fmt.Errorf("list collections for %s: %w", profile.ID, err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	owner := CollectionOwnerDTO{
		ID:              profile.ID,
		Username:        profile.Username,
		DisplayName:     profile.DisplayName,
		AvatarURL:       s.optionalMediaURL(profile.AvatarStorageKey),
		PrimaryLanguage: profile.PrimaryLanguage,
		IsFollowing:     profile.IsFollowing,
	}

	items := make([]CollectionDTO, 0, len(rows))
	for _, r := range rows {
		items = append(items, CollectionDTO{
			ID:          r.ID,
			Owner:       owner,
			Name:        r.Name,
			Description: r.Description,
			IsPublic:    r.IsPublic,
			PoemsCount:  r.PoemsCount,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.UpdatedAt,
		})
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = EncodeCursor(last.CreatedAt, last.ID)
	}

	return CollectionListResult{
		Items:      items,
		Pagination: PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// GetCollection returns a collection's metadata and paginated visible poems,
// enforcing privacy, owner suspension, bidirectional blocks, and poem visibility filters.
func (s *Service) GetCollection(ctx context.Context, collectionID uuid.UUID, viewerID uuid.NullUUID, in ListCollectionsInput) (CollectionDetailResult, *platform.ErrorResponse) {
	limit, errResp := ValidatePageLimit(in.Limit)
	if errResp != nil {
		return CollectionDetailResult{}, errResp
	}

	cursor, errResp := DecodeCursor(in.Cursor)
	if errResp != nil {
		return CollectionDetailResult{}, errResp
	}

	if s.queries == nil {
		return CollectionDetailResult{}, platform.ServiceUnavailable("Database unavailable.")
	}

	header, err := s.queries.GetCollectionDetailHeaderByID(ctx, db.GetCollectionDetailHeaderByIDParams{
		ViewerID: viewerID,
		ID:       collectionID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CollectionDetailResult{}, platform.NotFound(platform.CodeNotFound, "Collection not found.")
	}
	if err != nil {
		return CollectionDetailResult{}, platform.Internal(fmt.Errorf("get collection %s: %w", collectionID, err))
	}

	isOwner := viewerID.Valid && viewerID.UUID == header.OwnerID
	if header.OwnerStatus != "active" || header.IsBlocked || (!header.IsPublic && !isOwner) {
		return CollectionDetailResult{}, platform.NotFound(platform.CodeNotFound, "Collection not found.")
	}

	var cursorTS *time.Time
	var cursorID uuid.NullUUID
	if cursor != nil {
		ts := cursor.Timestamp
		cursorTS = &ts
		cursorID = uuid.NullUUID{UUID: cursor.ID, Valid: true}
	}

	rows, err := s.queries.ListCollectionPoems(ctx, db.ListCollectionPoemsParams{
		ViewerID:     viewerID,
		CollectionID: collectionID,
		CursorTs:     cursorTS,
		CursorID:     cursorID,
		PageLimit:    limit + 1,
	})
	if err != nil {
		return CollectionDetailResult{}, platform.Internal(fmt.Errorf("list poems in collection %s: %w", collectionID, err))
	}

	hasMore := len(rows) > int(limit)
	if hasMore {
		rows = rows[:limit]
	}

	poemIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		poemIDs = append(poemIDs, r.ID)
	}
	tagsByPoem, err := s.loadHashtagsMap(ctx, poemIDs)
	if err != nil {
		return CollectionDetailResult{}, platform.Internal(fmt.Errorf("batch load collection poem hashtags: %w", err))
	}

	poemItems := make([]PoemDTO, 0, len(rows))
	for _, r := range rows {
		poemItems = append(poemItems, s.buildListPoemDTO(poemRowFields{
			id:                     r.ID,
			authorID:               r.AuthorID,
			authorUsername:         r.AuthorUsername,
			authorDisplayName:      r.AuthorDisplayName,
			authorPrimaryLanguage:  r.AuthorPrimaryLanguage,
			authorAvatarStorageKey: r.AuthorAvatarStorageKey,
			isFollowing:            r.IsFollowing,
			title:                  r.Title,
			content:                r.Content,
			language:               r.Language,
			secondaryLanguages:     r.SecondaryLanguages,
			status:                 r.Status,
			prosodyResult:          r.ProsodyResult,
			likesCount:             r.LikesCount,
			commentsCount:          r.CommentsCount,
			repostsCount:           r.RepostsCount,
			isLiked:                r.IsLiked,
			isReposted:             r.IsReposted,
			publishedAt:            r.PublishedAt,
			createdAt:              r.CreatedAt,
			updatedAt:              r.UpdatedAt,
		}, tagsByPoem[r.ID]))
	}

	var nextCursor string
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		nextCursor = EncodeCursor(last.AddedAt, last.ID)
	}

	return CollectionDetailResult{
		Data: CollectionDetailDTO{
			Collection: s.headerRowToCollectionDTO(header),
			Poems:      poemItems,
		},
		Pagination: PaginationDTO{NextCursor: nextCursor, HasMore: hasMore},
	}, nil
}

// UpdateCollection partially updates an owned collection's name, description, and/or visibility.
func (s *Service) UpdateCollection(ctx context.Context, actorID, collectionID uuid.UUID, in UpdateCollectionInput) (CollectionDTO, *platform.ErrorResponse) {
	clean, fields := ValidateUpdateCollectionInput(in)
	if len(fields) > 0 {
		return CollectionDTO{}, platform.ValidationError("One or more fields are invalid.", fields)
	}
	if s.pool == nil || s.queries == nil {
		return CollectionDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("begin update collection tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	col, errResp := lockCollectionForOwner(ctx, qtx, actorID, collectionID)
	if errResp != nil {
		return CollectionDTO{}, errResp
	}

	mergedName := col.Name
	if clean.Name != nil {
		mergedName = *clean.Name
	}
	mergedDesc := col.Description
	if clean.Description != nil {
		mergedDesc = *clean.Description
	}
	mergedPublic := col.IsPublic
	if clean.IsPublic != nil {
		mergedPublic = *clean.IsPublic
	}

	if _, err := qtx.UpdateCollectionFields(ctx, db.UpdateCollectionFieldsParams{
		ID:          col.ID,
		Name:        mergedName,
		Description: mergedDesc,
		IsPublic:    mergedPublic,
	}); err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("update collection %s: %w", col.ID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("commit update collection tx: %w", err))
	}

	return s.loadCollectionDTO(ctx, col.ID, uuid.NullUUID{UUID: actorID, Valid: true})
}

// DeleteCollection permanently deletes an owned collection and cascades collection_poems.
func (s *Service) DeleteCollection(ctx context.Context, actorID, collectionID uuid.UUID) *platform.ErrorResponse {
	if s.pool == nil || s.queries == nil {
		return platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return platform.Internal(fmt.Errorf("begin delete collection tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	col, errResp := lockCollectionForOwner(ctx, qtx, actorID, collectionID)
	if errResp != nil {
		return errResp
	}

	if err := qtx.DeleteCollectionByID(ctx, col.ID); err != nil {
		return platform.Internal(fmt.Errorf("delete collection %s: %w", col.ID, err))
	}

	if err := tx.Commit(ctx); err != nil {
		return platform.Internal(fmt.Errorf("commit delete collection tx: %w", err))
	}
	return nil
}

// AddPoemToCollection idempotently adds a visible published poem to an owned collection and updates poems_count atomically.
func (s *Service) AddPoemToCollection(ctx context.Context, actorID, collectionID, poemID uuid.UUID) (CollectionPoemStatusDTO, *platform.ErrorResponse) {
	if poemID == uuid.Nil {
		return CollectionPoemStatusDTO{}, platform.ValidationError("One or more fields are invalid.", map[string][]string{
			"poemId": {"Must be a valid poem ID."},
		})
	}
	if s.pool == nil || s.queries == nil {
		return CollectionPoemStatusDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("begin add poem to collection tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	// Maintain poems -> collections lock order: lock poem FOR SHARE before collection FOR UPDATE.
	poem, err := qtx.GetPoemForCollectionAdd(ctx, db.GetPoemForCollectionAddParams{
		ActorID: actorID,
		PoemID:  poemID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CollectionPoemStatusDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}
	if err != nil {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("lookup poem %s for collection add: %w", poemID, err))
	}
	if poem.Status != StatusPublished || poem.IsHidden || poem.AuthorStatus != "active" || poem.IsBlocked {
		return CollectionPoemStatusDTO{}, platform.NotFound(platform.CodeNotFound, "Poem not found.")
	}

	col, errResp := lockCollectionForOwner(ctx, qtx, actorID, collectionID)
	if errResp != nil {
		return CollectionPoemStatusDTO{}, errResp
	}

	poemsCount := col.PoemsCount
	if _, err := qtx.AddPoemToCollection(ctx, db.AddPoemToCollectionParams{
		CollectionID: col.ID,
		PoemID:       poem.ID,
	}); err == nil {
		poemsCount, err = qtx.IncrementCollectionPoemsCount(ctx, col.ID)
		if err != nil {
			return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("increment collection %s poems_count: %w", col.ID, err))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("insert collection poem: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("commit add poem to collection tx: %w", err))
	}

	return CollectionPoemStatusDTO{
		CollectionID: col.ID,
		PoemID:       poem.ID,
		InCollection: true,
		PoemsCount:   poemsCount,
	}, nil
}

// RemovePoemFromCollection idempotently removes a poem from an owned collection and decrements poems_count atomically.
func (s *Service) RemovePoemFromCollection(ctx context.Context, actorID, collectionID, poemID uuid.UUID) (CollectionPoemStatusDTO, *platform.ErrorResponse) {
	if s.pool == nil || s.queries == nil {
		return CollectionPoemStatusDTO{}, platform.ServiceUnavailable("Database unavailable.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("begin remove poem from collection tx: %w", err))
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	qtx := db.New(tx)
	// Maintain poems -> collections lock order when poem still exists so DeletePoem / DeleteMe
	// and RemovePoemFromCollection serialize cleanly without deadlocking on collection_poems.
	if _, err := qtx.LockPoemForShare(ctx, poemID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("lock poem %s for collection remove: %w", poemID, err))
	}

	col, errResp := lockCollectionForOwner(ctx, qtx, actorID, collectionID)
	if errResp != nil {
		return CollectionPoemStatusDTO{}, errResp
	}

	poemsCount := col.PoemsCount
	if _, err := qtx.RemovePoemFromCollection(ctx, db.RemovePoemFromCollectionParams{
		CollectionID: col.ID,
		PoemID:       poemID,
	}); err == nil {
		poemsCount, err = qtx.DecrementCollectionPoemsCount(ctx, col.ID)
		if err != nil {
			return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("decrement collection %s poems_count: %w", col.ID, err))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("delete collection poem: %w", err))
	}

	if err := tx.Commit(ctx); err != nil {
		return CollectionPoemStatusDTO{}, platform.Internal(fmt.Errorf("commit remove poem from collection tx: %w", err))
	}

	return CollectionPoemStatusDTO{
		CollectionID: col.ID,
		PoemID:       poemID,
		InCollection: false,
		PoemsCount:   poemsCount,
	}, nil
}

func (s *Service) loadCollectionDTO(ctx context.Context, collectionID uuid.UUID, viewerID uuid.NullUUID) (CollectionDTO, *platform.ErrorResponse) {
	header, err := s.queries.GetCollectionDetailHeaderByID(ctx, db.GetCollectionDetailHeaderByIDParams{
		ViewerID: viewerID,
		ID:       collectionID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CollectionDTO{}, platform.NotFound(platform.CodeNotFound, "Collection not found.")
	}
	if err != nil {
		return CollectionDTO{}, platform.Internal(fmt.Errorf("reload collection %s: %w", collectionID, err))
	}
	return s.headerRowToCollectionDTO(header), nil
}

func (s *Service) headerRowToCollectionDTO(header db.GetCollectionDetailHeaderByIDRow) CollectionDTO {
	return CollectionDTO{
		ID: header.ID,
		Owner: CollectionOwnerDTO{
			ID:              header.OwnerID,
			Username:        header.OwnerUsername,
			DisplayName:     header.OwnerDisplayName,
			AvatarURL:       s.optionalMediaURL(header.OwnerAvatarStorageKey),
			PrimaryLanguage: header.OwnerPrimaryLanguage,
			IsFollowing:     header.IsFollowing,
		},
		Name:        header.Name,
		Description: header.Description,
		IsPublic:    header.IsPublic,
		PoemsCount:  header.PoemsCount,
		CreatedAt:   header.CreatedAt,
		UpdatedAt:   header.UpdatedAt,
	}
}

func lockCollectionForOwner(ctx context.Context, qtx *db.Queries, actorID, collectionID uuid.UUID) (db.Collection, *platform.ErrorResponse) {
	col, err := qtx.GetCollectionByIDForUpdate(ctx, collectionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Collection{}, platform.NotFound(platform.CodeNotFound, "Collection not found.")
	}
	if err != nil {
		return db.Collection{}, platform.Internal(fmt.Errorf("lock collection %s: %w", collectionID, err))
	}
	if col.OwnerID != actorID {
		if !col.IsPublic {
			return db.Collection{}, platform.NotFound(platform.CodeNotFound, "Collection not found.")
		}
		owner, ownerErr := qtx.GetUserByID(ctx, col.OwnerID)
		if errors.Is(ownerErr, pgx.ErrNoRows) || (ownerErr == nil && owner.Status != "active") {
			return db.Collection{}, platform.NotFound(platform.CodeNotFound, "Collection not found.")
		}
		if ownerErr != nil {
			return db.Collection{}, platform.Internal(fmt.Errorf("lookup collection owner %s: %w", col.OwnerID, ownerErr))
		}
		blocked, blockErr := qtx.IsBlockedBetween(ctx, db.IsBlockedBetweenParams{
			BlockerID: actorID,
			BlockedID: col.OwnerID,
		})
		if blockErr != nil {
			return db.Collection{}, platform.Internal(fmt.Errorf("check block for collection %s: %w", collectionID, blockErr))
		}
		if blocked {
			return db.Collection{}, platform.NotFound(platform.CodeNotFound, "Collection not found.")
		}
		return db.Collection{}, platform.Forbidden(platform.CodeForbidden, "You do not own this collection.")
	}
	return col, nil
}
