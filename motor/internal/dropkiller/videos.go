package dropkiller

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
)

type AgeGroup struct {
	Range  string `json:"rango"`
	Buyers int64  `json:"compradores"`
}

type Video struct {
	Title      string         `json:"titulo,omitempty"`
	Angle      string         `json:"angulo,omitempty"`
	Link       string         `json:"enlace,omitempty"`
	Media      string         `json:"video_url,omitempty"`
	Image      string         `json:"miniatura,omitempty"`
	Views      *int64         `json:"vistas,omitempty"`
	Sales      *int64         `json:"ventas_atribuidas,omitempty"`
	ActiveDays *int64         `json:"dias_activo,omitempty"`
	NameMatch  bool           `json:"coincidencia_por_nombre,omitempty"`
	Ages       []AgeGroup     `json:"edades,omitempty"`
	History    []HistoryPoint `json:"historial,omitempty"`
}

func videoFromAd(ad map[string]any) (Video, bool) {
	creative, _ := ad["creative"].(map[string]any)
	creative = fields(creative)
	media := fields(object(ad["video"]))
	video := Video{
		Title:      trimAdText(first(label(ad, "hook", "headline", "adheadline", "title"), label(creative, "title", "headline")), 100),
		Angle:      trimAdText(first(label(ad, "angle", "adangle", "marketingangle", "angulo"), label(creative, "angle", "adangle")), 100),
		Link:       PublicImageURL(label(ad, "externalurl", "adurl", "adlink", "adlibraryurl", "permalink", "snapshoturl", "adsnapshoturl", "appurl", "url", "link")),
		Media:      PublicImageURL(first(label(ad, "videourl", "videosrc", "videohdurl", "videosdurl", "video"), label(media, "videourl", "url", "src"), label(creative, "videourl", "videosrc"))),
		Image:      first(imageFrom(media), imageFrom(creative), imageFrom(ad)),
		Views:      metric(ad, "videoviews", "views", "vistas"),
		Sales:      metric(ad, "attributedsales", "attributedpurchases", "attributedorders", "salesattributed", "ventasatribuidas"),
		ActiveDays: metric(ad, "activedays"),
	}
	if video.Link == "" {
		video.Link = PublicImageURL(first(label(creative, "adurl", "permalink"), label(media, "permalink")))
	}
	if video.Media == "" && (video.Link == "" || !isVideoLink(video.Link) && !strings.EqualFold(first(label(ad, "mediatype", "creativetype", "format"), label(creative, "mediatype", "type", "format")), "video")) {
		return Video{}, false
	}
	for _, item := range objectRows(ad["buyerages"]) {
		row := fields(object(item))
		age := trimAdText(label(row, "age", "agerange", "range", "rango"), 32)
		if buyers := number(row, "buyers", "count", "compradores"); age != "" && buyers > 0 {
			video.Ages = append(video.Ages, AgeGroup{Range: age, Buyers: buyers})
		}
	}
	for _, day := range historyRows(ad["dailyattributedsales"], "attributedsales", "attributedpurchases", "ventasatribuidas", "sales", "ventas") {
		if day.Sales != nil {
			video.History = append(video.History, HistoryPoint{Date: day.Date, Sales: day.Sales})
		}
	}
	return video, true
}

func object(value any) map[string]any {
	row, _ := value.(map[string]any)
	return row
}

func objectRows(value any) []any {
	rows, _ := productRows(value, 0)
	return rows
}

func trimAdText(value string, maxRunes int) string {
	runes := []rune(strings.Join(strings.Fields(value), " "))
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return string(runes)
}

func isVideoLink(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	host, path := strings.ToLower(u.Hostname()), strings.ToLower(u.Path)
	if strings.HasSuffix(path, ".mp4") || strings.HasSuffix(path, ".webm") {
		return true
	}
	return (host == "facebook.com" || strings.HasSuffix(host, ".facebook.com")) &&
		(strings.Contains(path, "/reel/") || strings.Contains(path, "/videos/")) ||
		(host == "instagram.com" || strings.HasSuffix(host, ".instagram.com")) && strings.HasPrefix(path, "/reel/") ||
		(host == "tiktok.com" || strings.HasSuffix(host, ".tiktok.com")) && strings.Contains(path, "/video/")
}

func sortVideos(videos []Video) {
	n := func(value *int64) int64 {
		if value == nil {
			return -1
		}
		return *value
	}
	slices.SortStableFunc(videos, func(a, b Video) int {
		return cmp.Or(cmp.Compare(n(b.Sales), n(a.Sales)), cmp.Compare(n(b.Views), n(a.Views)), cmp.Compare(n(b.ActiveDays), n(a.ActiveDays)))
	})
}
