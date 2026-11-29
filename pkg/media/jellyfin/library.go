package jellyfin

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	hubCount   = 24
	searchSize = 30
	seeAll     = 200
	childMost  = 500
	maxPicture = 16 << 20
	tick       = 100 * time.Nanosecond

	fields = "Overview,PrimaryImageAspectRatio,MediaSources,MediaStreams,ChildCount," +
		"RecursiveItemCount,ParentId"
)

// Row kinds a Hub identifier starts with; see Library.HubItems.
const (
	rowResume = "resume"
	rowNextUp = "nextup"
	rowLatest = "latest"
)

// Library is a signed-in Jellyfin user on one server.
type Library struct {
	Server
	User string
}

type Section struct {
	Key   string
	Title string
	Type  string
}

type Hub struct {
	Title      string
	Key        string
	Identifier string
	Items      []Item
	More       bool
}

type Sort struct {
	Key     string
	Title   string
	Desc    string
	Default string
	Letters bool
}

type Letter struct {
	Title string
	Key   string
	Size  int
}

type Query struct {
	Sort      string
	Unwatched bool
	Genre     string
}

type Category struct {
	Title string
	Genre string
	Art   string
	Blend string
}

type Item struct {
	RatingKey string
	Key       string
	Type      string
	Title     string
	Show      string
	Season    string
	Summary   string
	Year      int
	Season0   int
	Episode   int
	Thumb     string
	Poster    string
	Art       string
	Duration  time.Duration
	Offset    time.Duration
	Viewed    bool
	Children  int
	Unwatched int
	Media     []Media
	Subtitles []Subtitle
	Provider  string
}

type Subtitle struct {
	ID       string
	Part     string
	Title    string
	Selected bool
}

type Media struct {
	Container string
	Video     string
	Audio     string
	Width     int
	Height    int
	Parts     []Part
}

type Part struct {
	Key       string
	Container string
}

func (i Item) Playable() bool {
	switch i.Type {
	case "movie", "episode", "clip", "track":
		return true
	}
	return false
}

func (i Item) Progress() float64 {
	if i.Duration <= 0 || i.Offset <= 0 {
		return 0
	}
	return min(float64(i.Offset)/float64(i.Duration), 1)
}

// What Jellyfin sends back.

type userData struct {
	PlaybackPositionTicks int64
	Played                bool
	UnplayedItemCount     *int
}

type stream struct {
	Index        int
	Type         string
	Codec        string
	DisplayTitle string
	Title        string
	Language     string
	IsDefault    bool
	Width        int
	Height       int
}

type source struct {
	ID                         string `json:"Id"`
	Container                  string
	SupportsDirectPlay         bool
	SupportsDirectStream       bool
	SupportsTranscoding        bool
	TranscodingURL             string `json:"TranscodingUrl"`
	TranscodingSubProtocol     string
	MediaStreams               []stream
	DefaultSubtitleStreamIndex *int
	RunTimeTicks               int64
}

type dto struct {
	ID                 string `json:"Id"`
	Name               string
	Type               string
	CollectionType     string
	Overview           string
	ProductionYear     int
	IndexNumber        int
	ParentIndexNumber  int
	SeriesName         string
	SeriesID           string `json:"SeriesId"`
	SeasonName         string
	SeasonID           string `json:"SeasonId"`
	Album              string
	AlbumArtist        string
	AlbumID            string `json:"AlbumId"`
	RunTimeTicks       int64
	ChildCount         int
	RecursiveItemCount int
	ImageTags          map[string]string
	BackdropImageTags  []string
	ParentBackdropID   string   `json:"ParentBackdropItemId"`
	ParentBackdropTags []string `json:"ParentBackdropImageTags"`
	SeriesPrimaryTag   string   `json:"SeriesPrimaryImageTag"`
	AlbumPrimaryTag    string   `json:"AlbumPrimaryImageTag"`
	UserData           *userData
	MediaSources       []source
}

type page struct {
	Items            []dto
	TotalRecordCount int
}

func (l *Library) base(q url.Values) url.Values {
	if q == nil {
		q = url.Values{}
	}
	q.Set("userId", l.User)
	if q.Get("fields") == "" {
		q.Set("fields", fields)
	}
	q.Set("enableUserData", "true")
	q.Set("imageTypeLimit", "1")
	return q
}

// kinds maps Jellyfin item types onto the words the app uses.
var kinds = map[string]string{
	"Movie":       "movie",
	"Series":      "show",
	"Season":      "season",
	"Episode":     "episode",
	"MusicAlbum":  "album",
	"MusicArtist": "artist",
	"Audio":       "track",
	"Video":       "clip",
	"MusicVideo":  "clip",
	"BoxSet":      "collection",
	"Folder":      "folder",
}

// sectionKinds is what each library type lists at its top level.
var sectionKinds = map[string]struct{ kind, items string }{
	"movies":      {"movie", "Movie"},
	"tvshows":     {"show", "Series"},
	"music":       {"artist", "MusicAlbum"},
	"homevideos":  {"movie", "Video"},
	"musicvideos": {"movie", "MusicVideo"},
}

func (l *Library) Sections(ctx context.Context) ([]Section, error) {
	var r page
	if err := l.call(ctx, http.MethodGet, "/UserViews", url.Values{"userId": {l.User}}, nil,
		&r); err != nil {
		return nil, err
	}
	var out []Section
	for _, v := range r.Items {
		k, ok := sectionKinds[v.CollectionType]
		if !ok {
			continue
		}
		out = append(out, Section{Key: v.ID + "|" + v.CollectionType, Title: v.Name, Type: k.kind})
	}
	return out, nil
}

func split(section string) (id, collection string) {
	id, collection, _ = strings.Cut(section, "|")
	return id, collection
}

func (l *Library) items(ctx context.Context, path string, q url.Values) ([]Item, int, error) {
	var r page
	if err := l.call(ctx, http.MethodGet, path, l.base(q), nil, &r); err != nil {
		return nil, 0, err
	}
	return l.listed(r.Items), r.TotalRecordCount, nil
}

func (l *Library) listed(ds []dto) []Item {
	out := make([]Item, 0, len(ds))
	for _, d := range ds {
		out = append(out, l.item(d))
	}
	return out
}

func (l *Library) resume(ctx context.Context, parent string, n int) ([]Item, error) {
	q := url.Values{"limit": {strconv.Itoa(n)}, "mediaTypes": {"Video"}}
	if parent != "" {
		q.Set("parentId", parent)
	}
	items, _, err := l.items(ctx, "/UserItems/Resume", q)
	return items, err
}

func (l *Library) nextUp(ctx context.Context, parent string, n int) ([]Item, error) {
	q := url.Values{"limit": {strconv.Itoa(n)}, "enableResumable": {"false"}}
	if parent != "" {
		q.Set("parentId", parent)
	}
	items, _, err := l.items(ctx, "/Shows/NextUp", q)
	return items, err
}

func (l *Library) latest(ctx context.Context, parent string, n int) ([]Item, error) {
	var ds []dto
	q := l.base(url.Values{"limit": {strconv.Itoa(n)}, "parentId": {parent}})
	if err := l.call(ctx, http.MethodGet, "/Items/Latest", q, nil, &ds); err != nil {
		return nil, err
	}
	return l.listed(ds), nil
}

// Promoted is the home screen: continue watching, next up, then the newest of every library.
func (l *Library) Promoted(ctx context.Context) ([]Hub, error) {
	var out []Hub
	add := func(title, id string, items []Item, err error) error {
		if err != nil {
			return err
		}
		if len(items) > 0 {
			out = append(out, Hub{Title: title, Identifier: id, Items: items,
				More: len(items) >= hubCount})
		}
		return nil
	}
	items, err := l.resume(ctx, "", hubCount)
	if err := add(say("jellyfin.row.resume"), rowResume+"|", items, err); err != nil {
		return nil, err
	}
	items, err = l.nextUp(ctx, "", hubCount)
	if err := add(say("jellyfin.row.nextup"), rowNextUp+"|", items, err); err != nil {
		return nil, err
	}
	sections, err := l.Sections(ctx)
	if err != nil {
		return nil, err
	}
	for _, sc := range sections {
		id, _ := split(sc.Key)
		items, err := l.latest(ctx, id, hubCount)
		title := sayf("jellyfin.row.latest_in", map[string]any{"Name": sc.Title})
		if err := add(title, rowLatest+"|"+id, items, err); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SectionHubs are the rows on top of one library.
func (l *Library) SectionHubs(ctx context.Context, section string) ([]Hub, error) {
	id, collection := split(section)
	var out []Hub
	add := func(title, ident string, items []Item, err error) error {
		if err != nil {
			return err
		}
		if len(items) > 0 {
			out = append(out, Hub{Title: title, Identifier: ident, Items: items,
				More: len(items) >= hubCount})
		}
		return nil
	}
	if collection != "music" {
		items, err := l.resume(ctx, id, hubCount)
		if err := add(say("jellyfin.row.resume"), rowResume+"|"+id, items, err); err != nil {
			return nil, err
		}
	}
	if collection == "tvshows" {
		items, err := l.nextUp(ctx, id, hubCount)
		if err := add(say("jellyfin.row.nextup"), rowNextUp+"|"+id, items, err); err != nil {
			return nil, err
		}
	}
	items, err := l.latest(ctx, id, hubCount)
	if err := add(say("jellyfin.row.latest"), rowLatest+"|"+id, items, err); err != nil {
		return nil, err
	}
	return out, nil
}

func (l *Library) HubItems(ctx context.Context, identifier string) ([]Item, error) {
	kind, parent, _ := strings.Cut(identifier, "|")
	switch kind {
	case rowResume:
		return l.resume(ctx, parent, seeAll)
	case rowNextUp:
		return l.nextUp(ctx, parent, seeAll)
	case rowLatest:
		return l.latest(ctx, parent, seeAll)
	}
	return nil, fmt.Errorf("jellyfin: row %q: unknown", identifier)
}

func (l *Library) Search(ctx context.Context, query string) ([]Hub, error) {
	groups := []struct{ title, types string }{
		{say("jellyfin.search.movies"), "Movie"},
		{say("jellyfin.search.shows"), "Series"},
		{say("jellyfin.search.episodes"), "Episode"},
		{say("jellyfin.search.music"), "MusicAlbum,Audio"},
	}
	var out []Hub
	for _, g := range groups {
		items, _, err := l.items(ctx, "/Items", url.Values{
			"searchTerm": {query}, "recursive": {"true"}, "includeItemTypes": {g.types},
			"limit": {strconv.Itoa(searchSize)},
		})
		if err != nil {
			return nil, err
		}
		if len(items) > 0 {
			out = append(out, Hub{Title: g.title, Items: items})
		}
	}
	return out, nil
}

func (l *Library) Items(
	ctx context.Context,
	section string,
	q Query,
	start, size int,
) ([]Item, int, error) {
	id, collection := split(section)
	k, ok := sectionKinds[collection]
	if !ok {
		return nil, 0, fmt.Errorf("jellyfin: library %q: unknown kind", section)
	}
	v := url.Values{
		"parentId": {id}, "recursive": {"true"}, "includeItemTypes": {k.items},
		"startIndex": {strconv.Itoa(start)}, "limit": {strconv.Itoa(size)},
		"fields": {"PrimaryImageAspectRatio,ChildCount,RecursiveItemCount"},
	}
	by, desc := sortOf(q.Sort)
	v.Set("sortBy", by)
	v.Set("sortOrder", "Ascending")
	if desc {
		v.Set("sortOrder", "Descending")
	}
	if q.Unwatched {
		v.Set("isPlayed", "false")
	}
	if q.Genre != "" {
		v.Set("genreIds", q.Genre)
	}
	return l.items(ctx, "/Items", v)
}

func sortOf(key string) (by string, desc bool) {
	if key == "" || key == randomSort {
		if key == randomSort {
			return "Random", false
		}
		return "SortName", false
	}
	by, dir, _ := strings.Cut(key, ":")
	switch by {
	case "SortName":
		by = "SortName,ProductionYear"
	case "PremiereDate":
		by = "PremiereDate,SortName"
	}
	return by, dir == "desc"
}

const randomSort = "random"

// Sorts are fixed in Jellyfin; these are the ones its own clients offer.
func (l *Library) Sorts(_ context.Context, section string) ([]Sort, error) {
	_, collection := split(section)
	sorts := []Sort{
		{Key: "SortName", Title: say("jellyfin.sort.title"), Default: "asc"},
		{Key: "DateCreated", Title: say("jellyfin.sort.added"), Default: "desc"},
		{Key: "PremiereDate", Title: say("jellyfin.sort.released"), Default: "desc"},
		{Key: "CommunityRating", Title: say("jellyfin.sort.rating"), Default: "desc"},
	}
	if collection != "music" {
		sorts = append(sorts,
			Sort{Key: "DatePlayed", Title: say("jellyfin.sort.played"), Default: "desc"},
			Sort{Key: "Runtime", Title: say("jellyfin.sort.runtime"), Default: "asc"},
		)
	}
	for i := range sorts {
		sorts[i].Desc = sorts[i].Key + ":desc"
	}
	return sorts, nil
}

// Letters are not offered: Jellyfin has no per-letter counts.
func (l *Library) Letters(context.Context, string) ([]Letter, error) { return nil, nil }

func (l *Library) Categories(ctx context.Context, section string) ([]Category, error) {
	id, collection := split(section)
	k, ok := sectionKinds[collection]
	if !ok {
		return nil, nil
	}
	var r page
	q := url.Values{
		"userId": {l.User}, "parentId": {id}, "includeItemTypes": {k.items},
		"sortBy": {"SortName"}, "enableImages": {"true"}, "imageTypeLimit": {"1"},
	}
	if err := l.call(ctx, http.MethodGet, "/Genres", q, nil, &r); err != nil {
		return nil, err
	}
	out := make([]Category, len(r.Items))
	var wg sync.WaitGroup
	for i, g := range r.Items {
		out[i] = Category{Title: g.Name, Genre: g.ID}
		wg.Go(func() { out[i].Art = l.genreArt(ctx, id, k.items, g.ID) })
	}
	wg.Wait()
	return out, nil
}

// genreArt is a backdrop from the best rated title in a genre. Jellyfin's own genre
// pictures are poster collages, which repeat posters when a genre holds few titles.
func (l *Library) genreArt(ctx context.Context, parent, types, genre string) string {
	var r page
	q := url.Values{
		"userId": {l.User}, "parentId": {parent}, "includeItemTypes": {types},
		"recursive": {"true"}, "genreIds": {genre}, "imageTypes": {"Backdrop"},
		"sortBy": {"CommunityRating,SortName"}, "sortOrder": {"Descending"}, "limit": {"1"},
		"enableImageTypes": {"Backdrop"}, "imageTypeLimit": {"1"}, "fields": {"ParentId"},
	}
	if err := l.call(ctx, http.MethodGet, "/Items", q, nil, &r); err != nil || len(r.Items) == 0 {
		return ""
	}
	d := r.Items[0]
	if len(d.BackdropImageTags) == 0 {
		return ""
	}
	return picture(d.ID, "Backdrop", d.BackdropImageTags[0])
}

func (l *Library) Children(ctx context.Context, id string) ([]Item, error) {
	it, err := l.Item(ctx, id)
	if err != nil {
		return nil, err
	}
	q := url.Values{"limit": {strconv.Itoa(childMost)}}
	switch it.Type {
	case "show":
		items, _, err := l.items(ctx, "/Shows/"+url.PathEscape(id)+"/Seasons", q)
		return items, err
	case "season":
		q.Set("seasonId", id)
		items, _, err := l.items(ctx, "/Shows/"+url.PathEscape(it.Provider)+"/Episodes", q)
		return items, err
	}
	q.Set("parentId", id)
	q.Set("sortBy", "ParentIndexNumber,IndexNumber,SortName")
	items, _, err := l.items(ctx, "/Items", q)
	return items, err
}

func (l *Library) Item(ctx context.Context, id string) (Item, error) {
	var d dto
	if err := l.call(ctx, http.MethodGet, "/Items/"+url.PathEscape(id), l.base(nil), nil,
		&d); err != nil {
		return Item{}, err
	}
	if d.ID == "" {
		return Item{}, fmt.Errorf("jellyfin: item %s: not found", id)
	}
	return l.item(d), nil
}

func (l *Library) SetWatched(ctx context.Context, it Item, watched bool) error {
	method := http.MethodPost
	if !watched {
		method = http.MethodDelete
	}
	return l.call(ctx, method, "/UserPlayedItems/"+url.PathEscape(it.RatingKey),
		url.Values{"userId": {l.User}}, nil, nil)
}

// picture is the image path a Picture call turns into a sized request.
func picture(id, kind, tag string) string {
	return id + "/" + kind + "/" + tag
}

func (l *Library) Picture(path string, width, height int) string {
	if path == "" {
		return ""
	}
	id, rest, ok := strings.Cut(path, "/")
	if !ok {
		return ""
	}
	kind, tag, _ := strings.Cut(rest, "/")
	q := url.Values{}
	q.Set("fillWidth", strconv.Itoa(width))
	q.Set("fillHeight", strconv.Itoa(height))
	q.Set("quality", "90")
	if tag != "" {
		q.Set("tag", tag)
	}
	return "/Items/" + url.PathEscape(id) + "/Images/" + url.PathEscape(kind) + "?" + q.Encode()
}

func (l *Library) Tinted(path, _ string, width, height int) string {
	return l.Picture(path, width, height)
}

func (l *Library) fetch(ctx context.Context, picture string) ([]byte, error) {
	if !strings.HasPrefix(picture, "/Items/") {
		return nil, ErrNoServer
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.Base+picture, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", l.ID.header(l.Token))
	res, err := l.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("jellyfin: picture: %w", err)
	}
	defer res.Body.Close()
	if err := status(res.StatusCode, "picture"); err != nil {
		return nil, err
	}
	return io.ReadAll(io.LimitReader(res.Body, maxPicture))
}

func (l *Library) item(d dto) Item {
	it := Item{
		RatingKey: d.ID,
		Key:       d.ID,
		Type:      kinds[d.Type],
		Title:     d.Name,
		Summary:   d.Overview,
		Year:      d.ProductionYear,
		Duration:  time.Duration(d.RunTimeTicks) * tick,
		Children:  d.ChildCount,
	}
	if it.Type == "" {
		it.Type = strings.ToLower(d.Type)
	}
	switch d.Type {
	case "Episode":
		it.Show, it.Season = d.SeriesName, d.SeasonName
		it.Season0, it.Episode = d.ParentIndexNumber, d.IndexNumber
		it.Provider = d.SeriesID
	case "Season":
		it.Show, it.Season0 = d.SeriesName, d.IndexNumber
		it.Provider = d.SeriesID
	case "Series":
		it.Children = d.ChildCount
	case "Audio":
		it.Show, it.Season, it.Episode = d.AlbumArtist, d.Album, d.IndexNumber
	case "MusicAlbum":
		it.Show = d.AlbumArtist
	}
	if u := d.UserData; u != nil {
		it.Offset = time.Duration(u.PlaybackPositionTicks) * tick
		it.Viewed = u.Played
		if u.UnplayedItemCount != nil {
			it.Unwatched = *u.UnplayedItemCount
		}
	}
	if tag := d.ImageTags["Primary"]; tag != "" {
		it.Thumb = picture(d.ID, "Primary", tag)
	}
	switch {
	case d.Type == "Episode" && d.SeriesPrimaryTag != "":
		it.Poster = picture(d.SeriesID, "Primary", d.SeriesPrimaryTag)
	case d.Type == "Season" && d.SeriesPrimaryTag != "" && it.Thumb == "":
		it.Poster = picture(d.SeriesID, "Primary", d.SeriesPrimaryTag)
	case d.Type == "Audio" && d.AlbumPrimaryTag != "":
		it.Poster = picture(d.AlbumID, "Primary", d.AlbumPrimaryTag)
	default:
		it.Poster = it.Thumb
	}
	if it.Thumb == "" {
		it.Thumb = it.Poster
	}
	switch {
	case len(d.BackdropImageTags) > 0:
		it.Art = picture(d.ID, "Backdrop", d.BackdropImageTags[0])
	case d.ParentBackdropID != "" && len(d.ParentBackdropTags) > 0:
		it.Art = picture(d.ParentBackdropID, "Backdrop", d.ParentBackdropTags[0])
	}
	if d.Type == "Season" || d.Type == "Series" {
		if it.Children == 0 {
			it.Children = d.RecursiveItemCount
		}
	}
	for i, s := range d.MediaSources {
		m := Media{Container: firstContainer(s.Container), Parts: []Part{{
			Key: s.ID, Container: firstContainer(s.Container),
		}}}
		for _, st := range s.MediaStreams {
			switch st.Type {
			case "Video":
				if m.Video == "" {
					m.Video, m.Width, m.Height = st.Codec, st.Width, st.Height
				}
			case "Audio":
				if m.Audio == "" {
					m.Audio = st.Codec
				}
			case "Subtitle":
				if i == 0 {
					it.Subtitles = append(it.Subtitles, Subtitle{
						ID: strconv.Itoa(st.Index), Part: s.ID, Title: subtitleTitle(st),
					})
				}
			}
		}
		it.Media = append(it.Media, m)
	}
	return it
}

func subtitleTitle(s stream) string {
	if s.DisplayTitle != "" {
		return s.DisplayTitle
	}
	if s.Title != "" {
		return s.Title
	}
	if s.Language != "" {
		return s.Language
	}
	return strings.ToUpper(s.Codec)
}

func firstContainer(c string) string {
	first, _, _ := strings.Cut(c, ",")
	return strings.ToLower(strings.TrimSpace(first))
}
