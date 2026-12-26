package layouts

type OG struct {
	Title       string
	Description string
	Image       string
	URL         string
}

func (o OG) twitterCard() string {
	if o.Image != "" {
		return "summary_large_image"
	}
	return "summary"
}
