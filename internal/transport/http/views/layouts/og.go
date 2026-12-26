package layouts

type OG struct {
	Title       string
	Description string
	Image       string
	ImageType   string
	ImageAlt    string
	ImageWidth  int
	ImageHeight int
	URL         string
}

func (o OG) twitterCard() string {
	if o.Image != "" {
		return "summary_large_image"
	}
	return "summary"
}
