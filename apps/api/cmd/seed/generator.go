package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/poems"
	"github.com/umarshahzad-dev/qafia/apps/api/internal/prosody"
	"golang.org/x/crypto/argon2"
)

const (
	argonMemory  uint32 = 64 * 1024
	argonTime    uint32 = 3
	argonThreads uint8  = 2
	argonKeyLen  uint32 = 32
	argonSaltLen        = 16
)

type seedConfig struct {
	Users    int
	Poems    int
	Seed     uint64
	Anchor   time.Time
	Reset    bool
	DBURL    string
	Password string
}

type seedUser struct {
	ID                uuid.UUID
	Email             string
	Username          string
	DisplayName       string
	PasswordHash      string
	Role              string
	Status            string
	EmailVerified     bool
	AgeConfirmedAt    time.Time
	TermsAcceptedAt   time.Time
	Bio               string
	Location          string
	Influences        []string
	Theme             string
	InterfaceLanguage string
	PrimaryLanguage   string
	SelectedLanguages []string
	FollowersCount    int32
	FollowingCount    int32
	PoemsCount        int32
	TokenVersion      int32
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type seedHashtag struct {
	ID            uuid.UUID
	NormalizedTag string
	DisplayTag    string
	CreatedAt     time.Time
}

type seedPoem struct {
	ID                 uuid.UUID
	AuthorID           uuid.UUID
	AuthorIdx          int
	Title              string
	Content            string
	Language           string
	SecondaryLanguages []string
	Status             string
	IsHidden           bool
	poemTags           []poems.NormalizedHashtag
	ProsodyResult      []byte
	SearchText         string
	LikesCount         int32
	CommentsCount      int32
	RepostsCount       int32
	PublishedAt        *time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type seedPoemHashtag struct {
	PoemID    uuid.UUID
	HashtagID uuid.UUID
}

type seedBlock struct {
	BlockerID uuid.UUID
	BlockedID uuid.UUID
	CreatedAt time.Time
}

type seedFollow struct {
	FollowerID  uuid.UUID
	FollowingID uuid.UUID
	CreatedAt   time.Time
}

type seedPoemLike struct {
	UserID    uuid.UUID
	PoemID    uuid.UUID
	CreatedAt time.Time
}

type seedRepost struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	PoemID    uuid.UUID
	CreatedAt time.Time
}

type seedComment struct {
	ID            uuid.UUID
	PoemID        uuid.UUID
	PoemIdx       int
	AuthorID      uuid.UUID
	AuthorIdx     int
	ParentID      *uuid.UUID
	ReplyToUserID *uuid.UUID
	Content       string
	LikesCount    int32
	RepliesCount  int32
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type seedDataset struct {
	Users        []seedUser
	Hashtags     []seedHashtag
	Poems        []seedPoem
	PoemHashtags []seedPoemHashtag
	Blocks       []seedBlock
	Follows      []seedFollow
	PoemLikes    []seedPoemLike
	Reposts      []seedRepost
	TopComments  []seedComment
	Replies      []seedComment
}

type pairKey uint64

func makeOrderedPair(a, b int) pairKey {
	if a > b {
		a, b = b, a
	}
	return pairKey(uint64(uint32(a))<<32 | uint64(uint32(b)))
}

func makeDirectedPair(a, b int) pairKey {
	return pairKey(uint64(uint32(a))<<32 | uint64(uint32(b)))
}

func makeUUIDv7(ts time.Time, rng *rand.Rand) uuid.UUID {
	var u uuid.UUID
	ms := uint64(ts.UnixMilli())
	u[0] = byte(ms >> 40)
	u[1] = byte(ms >> 32)
	u[2] = byte(ms >> 24)
	u[3] = byte(ms >> 16)
	u[4] = byte(ms >> 8)
	u[5] = byte(ms)

	lo := rng.Uint64()
	hi := rng.Uint32()
	binary.BigEndian.PutUint64(u[6:14], lo)
	binary.BigEndian.PutUint16(u[14:16], uint16(hi))

	u[6] = (u[6] & 0x0f) | 0x70 // version 7
	u[8] = (u[8] & 0x3f) | 0x80 // RFC 4122 variant
	return u
}

func hashDeterministicPassword(password string, seed uint64) string {
	saltInput := fmt.Sprintf("qafia-seed-argon2-salt:%d", seed)
	sum := sha256.Sum256([]byte(saltInput))
	salt := sum[:argonSaltLen]
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argonMemory,
		argonTime,
		argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)
}

func pickSkewedIndex(rng *rand.Rand, n int, exponent float64) int {
	if n <= 1 {
		return 0
	}
	idx := int(math.Pow(rng.Float64(), exponent) * float64(n))
	if idx >= n {
		idx = n - 1
	}
	return idx
}

func generateDataset(cfg seedConfig) (*seedDataset, error) {
	anchor := cfg.Anchor.UTC()
	rng := rand.New(rand.NewPCG(cfg.Seed, cfg.Seed^0x9e3779b97f4a7c15))
	passwordHash := hashDeterministicPassword(cfg.Password, cfg.Seed)

	ds := &seedDataset{
		Users: make([]seedUser, cfg.Users),
	}

	usersByLang := make(map[string][]int, len(supportedLanguages))
	userBaseTime := anchor.Add(-200 * 24 * time.Hour)

	for i := 0; i < cfg.Users; i++ {
		lang := supportedLanguages[i%len(supportedLanguages)]
		c := corpora[lang]
		createdAt := userBaseTime.Add(time.Duration(i) * time.Second)
		username := fmt.Sprintf("seed_user_%05d", i+1)
		email := fmt.Sprintf("%s@qafia.local", username)

		ds.Users[i] = seedUser{
			ID:                makeUUIDv7(createdAt, rng),
			Email:             email,
			Username:          username,
			DisplayName:       buildDisplayName(rng, lang, i),
			PasswordHash:      passwordHash,
			Role:              "user",
			Status:            "active",
			EmailVerified:     true,
			AgeConfirmedAt:    createdAt,
			TermsAcceptedAt:   createdAt,
			Bio:               c.bios[rng.IntN(len(c.bios))],
			Location:          c.locations[rng.IntN(len(c.locations))],
			Influences:        buildInfluences(rng, lang),
			Theme:             "system",
			InterfaceLanguage: "en",
			PrimaryLanguage:   lang,
			SelectedLanguages: buildSelectedLanguages(rng, lang),
			TokenVersion:      1,
			CreatedAt:         createdAt,
			UpdatedAt:         createdAt,
		}
		usersByLang[lang] = append(usersByLang[lang], i)
	}

	tagCatalog, tagsByLang := buildTagCatalog()
	ds.Hashtags = make([]seedHashtag, len(tagCatalog))
	tagBaseTime := anchor.Add(-210 * 24 * time.Hour)
	for i, t := range tagCatalog {
		createdAt := tagBaseTime.Add(time.Duration(i) * time.Second)
		ds.Hashtags[i] = seedHashtag{
			ID:            makeUUIDv7(createdAt, rng),
			NormalizedTag: t.NormalizedTag,
			DisplayTag:    t.DisplayTag,
			CreatedAt:     createdAt,
		}
	}

	blockedUndir := make(map[pairKey]struct{})
	if cfg.Users >= 2 {
		targetBlocks := int(math.Round(float64(cfg.Users) * 0.5))
		maxUniqueDirected := cfg.Users * (cfg.Users - 1)
		if targetBlocks > maxUniqueDirected/4 {
			targetBlocks = maxUniqueDirected / 4
		}
		seenDirBlocks := make(map[pairKey]struct{}, targetBlocks)
		ds.Blocks = make([]seedBlock, 0, targetBlocks)
		for attempts := 0; len(ds.Blocks) < targetBlocks && attempts < targetBlocks*20+100; attempts++ {
			a := rng.IntN(cfg.Users)
			b := rng.IntN(cfg.Users)
			if a == b {
				continue
			}
			dk := makeDirectedPair(a, b)
			if _, exists := seenDirBlocks[dk]; exists {
				continue
			}
			seenDirBlocks[dk] = struct{}{}
			blockedUndir[makeOrderedPair(a, b)] = struct{}{}
			ts := anchor.Add(-time.Duration(1+rng.IntN(180*24*3600)) * time.Second)
			ds.Blocks = append(ds.Blocks, seedBlock{
				BlockerID: ds.Users[a].ID,
				BlockedID: ds.Users[b].ID,
				CreatedAt: ts,
			})
		}

		targetFollows := cfg.Users * 10
		maxFollows := maxUniqueDirected - len(blockedUndir)*2
		if targetFollows > maxFollows {
			targetFollows = maxFollows
		}
		if targetFollows > 0 {
			seenFollows := make(map[pairKey]struct{}, targetFollows)
			ds.Follows = make([]seedFollow, 0, targetFollows)
			for attempts := 0; len(ds.Follows) < targetFollows && attempts < targetFollows*20+100; attempts++ {
				follower := rng.IntN(cfg.Users)
				following := pickSkewedIndex(rng, cfg.Users, 1.5)
				if follower == following {
					continue
				}
				if _, blk := blockedUndir[makeOrderedPair(follower, following)]; blk {
					continue
				}
				dk := makeDirectedPair(follower, following)
				if _, exists := seenFollows[dk]; exists {
					continue
				}
				seenFollows[dk] = struct{}{}
				ts := anchor.Add(-time.Duration(1+rng.IntN(180*24*3600)) * time.Second)
				ds.Follows = append(ds.Follows, seedFollow{
					FollowerID:  ds.Users[follower].ID,
					FollowingID: ds.Users[following].ID,
					CreatedAt:   ts,
				})
				ds.Users[follower].FollowingCount++
				ds.Users[following].FollowersCount++
			}
		}
	}

	isBlocked := func(a, b int) bool {
		if a == b {
			return false
		}
		_, ok := blockedUndir[makeOrderedPair(a, b)]
		return ok
	}

	// Build poems.
	if cfg.Poems > 0 {
		statuses := buildPoemStatusBuckets(rng, cfg.Poems)
		timeBuckets := buildPoemTimeBuckets(rng, cfg.Poems)
		ds.Poems = make([]seedPoem, cfg.Poems)
		ds.PoemHashtags = make([]seedPoemHashtag, 0, cfg.Poems*3)
		eligiblePoems := make([]int, 0, cfg.Poems)

		for i := 0; i < cfg.Poems; i++ {
			lang := supportedLanguages[i%len(supportedLanguages)]
			authorIdx := pickPoemAuthor(rng, lang, usersByLang, cfg.Users)
			title := buildPoemTitle(rng, lang, i)
			content := buildPoemContent(rng, lang)

			// Pick 1..5 distinct hashtags for this poem.
			tagCount := 1 + rng.IntN(5)
			chosenTags := pickPoemTags(rng, lang, tagCount, len(ds.Hashtags), tagsByLang)
			normTags := make([]poems.NormalizedHashtag, len(chosenTags))
			for idx, tagIdx := range chosenTags {
				t := ds.Hashtags[tagIdx]
				normTags[idx] = poems.NormalizedHashtag{
					NormalizedTag: t.NormalizedTag,
					DisplayTag:    t.DisplayTag,
				}
			}

			var status string
			var isHidden bool
			var publishedAt *time.Time
			var createdAt time.Time

			switch statuses[i] {
			case statusDraft:
				status = "draft"
				createdAt = randomTimeInWindow(rng, anchor, 30*24*time.Hour, 1*time.Second)
			case statusArchived:
				status = "archived"
				ts := timeForBucket(rng, anchor, timeBuckets[i])
				publishedAt = &ts
				createdAt = ts.Add(-time.Duration(1+rng.IntN(3600)) * time.Second)
			case statusHiddenPublished:
				status = "published"
				isHidden = true
				ts := timeForBucket(rng, anchor, timeBuckets[i])
				publishedAt = &ts
				createdAt = ts.Add(-time.Duration(1+rng.IntN(3600)) * time.Second)
			default:
				status = "published"
				ts := timeForBucket(rng, anchor, timeBuckets[i])
				publishedAt = &ts
				createdAt = ts.Add(-time.Duration(1+rng.IntN(3600)) * time.Second)
				ds.Users[authorIdx].PoemsCount++
				eligiblePoems = append(eligiblePoems, i)
			}

			poemID := makeUUIDv7(createdAt, rng)
			ds.Poems[i] = seedPoem{
				ID:                 poemID,
				AuthorID:           ds.Users[authorIdx].ID,
				AuthorIdx:          authorIdx,
				Title:              title,
				Content:            content,
				Language:           lang,
				SecondaryLanguages: buildSecondaryLanguages(rng, lang),
				Status:             status,
				IsHidden:           isHidden,
				poemTags:           normTags,
				PublishedAt:        publishedAt,
				CreatedAt:          createdAt,
				UpdatedAt:          createdAt,
			}

			for _, tagIdx := range chosenTags {
				ds.PoemHashtags = append(ds.PoemHashtags, seedPoemHashtag{
					PoemID:    poemID,
					HashtagID: ds.Hashtags[tagIdx].ID,
				})
			}
		}

		// Compute deterministic prosody_result in parallel without shared mutable state.
		if err := computeProsodyParallel(ds.Poems); err != nil {
			return nil, err
		}

		// Generate social activity strictly against published, non-hidden poems.
		if len(eligiblePoems) > 0 {
			generatePoemEngagement(rng, anchor, ds, eligiblePoems, isBlocked, cfg.Poems)
		}
	}

	return ds, nil
}

const (
	statusPublished uint8 = iota
	statusDraft
	statusArchived
	statusHiddenPublished
)

func buildPoemStatusBuckets(rng *rand.Rand, m int) []uint8 {
	out := make([]uint8, m)
	drafts := (m * 3) / 100
	archived := m / 100
	hidden := m / 100
	idx := 0
	for i := 0; i < drafts && idx < m; i++ {
		out[idx] = statusDraft
		idx++
	}
	for i := 0; i < archived && idx < m; i++ {
		out[idx] = statusArchived
		idx++
	}
	for i := 0; i < hidden && idx < m; i++ {
		out[idx] = statusHiddenPublished
		idx++
	}
	for idx < m {
		out[idx] = statusPublished
		idx++
	}
	rng.Shuffle(len(out), func(i, j int) {
		out[i], out[j] = out[j], out[i]
	})
	return out
}

const (
	window24h uint8 = iota
	window30d
	window180d
)

func buildPoemTimeBuckets(rng *rand.Rand, m int) []uint8 {
	out := make([]uint8, m)
	w24 := (m * 5) / 100
	if m >= 20 && w24 == 0 {
		w24 = 1
	}
	w30 := (m * 35) / 100
	idx := 0
	for i := 0; i < w24 && idx < m; i++ {
		out[idx] = window24h
		idx++
	}
	for i := 0; i < w30 && idx < m; i++ {
		out[idx] = window30d
		idx++
	}
	for idx < m {
		out[idx] = window180d
		idx++
	}
	rng.Shuffle(len(out), func(i, j int) {
		out[i], out[j] = out[j], out[i]
	})
	return out
}

func randomTimeInWindow(rng *rand.Rand, anchor time.Time, maxAge, minAge time.Duration) time.Time {
	spanSec := int64((maxAge - minAge) / time.Second)
	if spanSec <= 0 {
		return anchor.Add(-minAge)
	}
	offset := minAge + time.Duration(rng.Int64N(spanSec+1))*time.Second
	return anchor.Add(-offset)
}

func timeForBucket(rng *rand.Rand, anchor time.Time, bucket uint8) time.Time {
	switch bucket {
	case window24h:
		return randomTimeInWindow(rng, anchor, 24*time.Hour, 0)
	case window30d:
		return randomTimeInWindow(rng, anchor, 30*24*time.Hour, 24*time.Hour+time.Second)
	default:
		return randomTimeInWindow(rng, anchor, 180*24*time.Hour, 30*24*time.Hour+time.Second)
	}
}

func pickPoemAuthor(rng *rand.Rand, lang string, usersByLang map[string][]int, totalUsers int) int {
	pool := usersByLang[lang]
	if len(pool) > 0 && rng.IntN(100) < 85 {
		return pool[pickSkewedIndex(rng, len(pool), 1.4)]
	}
	return pickSkewedIndex(rng, totalUsers, 1.4)
}

func pickPoemTags(rng *rand.Rand, lang string, count, totalTags int, tagsByLang map[string][]int) []int {
	if count > totalTags {
		count = totalTags
	}
	langPool := tagsByLang[lang]
	chosen := make([]int, 0, count)
	seen := make(map[int]struct{}, count)
	for len(chosen) < count {
		var tagIdx int
		if len(langPool) > 0 && rng.IntN(100) < 85 {
			tagIdx = langPool[rng.IntN(len(langPool))]
		} else {
			tagIdx = rng.IntN(totalTags)
		}
		if _, ok := seen[tagIdx]; ok {
			continue
		}
		seen[tagIdx] = struct{}{}
		chosen = append(chosen, tagIdx)
	}
	return chosen
}

func computeProsodyParallel(items []seedPoem) error {
	if len(items) == 0 {
		return nil
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	if workers > len(items) {
		workers = len(items)
	}

	var next atomic.Int64
	var firstErr atomic.Value
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for {
				idx := int(next.Add(1) - 1)
				if idx >= len(items) {
					return
				}
				res := prosody.Analyze(items[idx].Language, items[idx].Content)
				b, err := json.Marshal(res)
				if err != nil {
					firstErr.CompareAndSwap(nil, fmt.Errorf("marshal prosody for poem %d: %w", idx, err))
					return
				}
				items[idx].ProsodyResult = b
				items[idx].SearchText = poems.BuildSearchText(items[idx].Language, items[idx].Title, items[idx].Content, items[idx].poemTags)
				items[idx].poemTags = nil
			}
		}()
	}
	wg.Wait()

	if v := firstErr.Load(); v != nil {
		return v.(error)
	}
	return nil
}

func randomEngagementTime(rng *rand.Rand, publishedAt *time.Time, anchor time.Time) time.Time {
	if publishedAt == nil {
		return anchor
	}
	span := anchor.Sub(*publishedAt)
	if span <= time.Second {
		return *publishedAt
	}
	offset := time.Duration(rng.Int64N(int64(span/time.Second)+1)) * time.Second
	return publishedAt.Add(offset)
}

func generatePoemEngagement(
	rng *rand.Rand,
	anchor time.Time,
	ds *seedDataset,
	eligiblePoems []int,
	isBlocked func(a, b int) bool,
	poemCount int,
) {
	numUsers := len(ds.Users)
	numEligible := len(eligiblePoems)

	// Likes (~3 per poem)
	targetLikes := poemCount * 3
	maxUniqueLikes := numUsers * numEligible
	if targetLikes > maxUniqueLikes {
		targetLikes = maxUniqueLikes
	}
	seenLikes := make(map[pairKey]struct{}, targetLikes)
	ds.PoemLikes = make([]seedPoemLike, 0, targetLikes)
	for attempts := 0; len(ds.PoemLikes) < targetLikes && attempts < targetLikes*15+100; attempts++ {
		poemIdx := eligiblePoems[pickSkewedIndex(rng, numEligible, 2.2)]
		actorIdx := rng.IntN(numUsers)
		if isBlocked(actorIdx, ds.Poems[poemIdx].AuthorIdx) {
			continue
		}
		k := makeDirectedPair(actorIdx, poemIdx)
		if _, exists := seenLikes[k]; exists {
			continue
		}
		seenLikes[k] = struct{}{}
		ts := randomEngagementTime(rng, ds.Poems[poemIdx].PublishedAt, anchor)
		ds.PoemLikes = append(ds.PoemLikes, seedPoemLike{
			UserID:    ds.Users[actorIdx].ID,
			PoemID:    ds.Poems[poemIdx].ID,
			CreatedAt: ts,
		})
		ds.Poems[poemIdx].LikesCount++
	}

	// Reposts (~0.4 per poem)
	targetReposts := (poemCount * 4) / 10
	if targetReposts > maxUniqueLikes {
		targetReposts = maxUniqueLikes
	}
	seenReposts := make(map[pairKey]struct{}, targetReposts)
	ds.Reposts = make([]seedRepost, 0, targetReposts)
	for attempts := 0; len(ds.Reposts) < targetReposts && attempts < targetReposts*15+100; attempts++ {
		poemIdx := eligiblePoems[pickSkewedIndex(rng, numEligible, 2.4)]
		actorIdx := rng.IntN(numUsers)
		if isBlocked(actorIdx, ds.Poems[poemIdx].AuthorIdx) {
			continue
		}
		k := makeDirectedPair(actorIdx, poemIdx)
		if _, exists := seenReposts[k]; exists {
			continue
		}
		seenReposts[k] = struct{}{}
		ts := randomEngagementTime(rng, ds.Poems[poemIdx].PublishedAt, anchor)
		ds.Reposts = append(ds.Reposts, seedRepost{
			ID:        makeUUIDv7(ts, rng),
			UserID:    ds.Users[actorIdx].ID,
			PoemID:    ds.Poems[poemIdx].ID,
			CreatedAt: ts,
		})
		ds.Poems[poemIdx].RepostsCount++
	}

	// Comments (~1 per poem: ~70% top-level, ~30% depth-2 replies)
	targetComments := poemCount
	targetTop := (targetComments * 70) / 100
	if targetTop == 0 && targetComments > 0 {
		targetTop = targetComments
	}
	targetReplies := targetComments - targetTop

	ds.TopComments = make([]seedComment, 0, targetTop)
	for attempts := 0; len(ds.TopComments) < targetTop && attempts < targetTop*10+100; attempts++ {
		poemIdx := eligiblePoems[pickSkewedIndex(rng, numEligible, 2.0)]
		actorIdx := rng.IntN(numUsers)
		if isBlocked(actorIdx, ds.Poems[poemIdx].AuthorIdx) {
			continue
		}
		p := &ds.Poems[poemIdx]
		ts := randomEngagementTime(rng, p.PublishedAt, anchor)
		pool := corpora[p.Language].comments
		body := pool[rng.IntN(len(pool))]
		ds.TopComments = append(ds.TopComments, seedComment{
			ID:        makeUUIDv7(ts, rng),
			PoemID:    p.ID,
			PoemIdx:   poemIdx,
			AuthorID:  ds.Users[actorIdx].ID,
			AuthorIdx: actorIdx,
			Content:   body,
			CreatedAt: ts,
			UpdatedAt: ts,
		})
		p.CommentsCount++
	}

	if len(ds.TopComments) > 0 && targetReplies > 0 {
		ds.Replies = make([]seedComment, 0, targetReplies)
		for attempts := 0; len(ds.Replies) < targetReplies && attempts < targetReplies*10+100; attempts++ {
			parentIdx := rng.IntN(len(ds.TopComments))
			parent := &ds.TopComments[parentIdx]
			p := &ds.Poems[parent.PoemIdx]
			actorIdx := rng.IntN(numUsers)
			if isBlocked(actorIdx, p.AuthorIdx) || isBlocked(actorIdx, parent.AuthorIdx) {
				continue
			}
			ts := randomEngagementTime(rng, &parent.CreatedAt, anchor)
			pool := corpora[p.Language].comments
			body := pool[rng.IntN(len(pool))]
			parentID := parent.ID
			replyToID := parent.AuthorID
			ds.Replies = append(ds.Replies, seedComment{
				ID:            makeUUIDv7(ts, rng),
				PoemID:        p.ID,
				PoemIdx:       parent.PoemIdx,
				AuthorID:      ds.Users[actorIdx].ID,
				AuthorIdx:     actorIdx,
				ParentID:      &parentID,
				ReplyToUserID: &replyToID,
				Content:       body,
				CreatedAt:     ts,
				UpdatedAt:     ts,
			})
			parent.RepliesCount++
			p.CommentsCount++
		}
	}
}
