package config

// SiteConfig represents the central personal and website configuration from site.yaml.
type SiteConfig struct {
	Site       SiteMeta     `yaml:"site"`
	Author     AuthorInfo   `yaml:"author"`
	Social     SocialLinks  `yaml:"social"`
	Typography Typography   `yaml:"typography"`
	Snoopy     SnoopyConfig `yaml:"snoopy"`
}

type SiteMeta struct {
	Title         string `yaml:"title"`
	Tagline       string `yaml:"tagline"`
	Language      string `yaml:"language"`
	ProductionURL string `yaml:"production_url"`
	PreviewURL    string `yaml:"preview_url"`
}

type AuthorInfo struct {
	Name      string   `yaml:"name"`
	Greeting  string   `yaml:"greeting"`
	Intro     []string `yaml:"intro"`
	Interests []string `yaml:"interests"`
	Exploring []string `yaml:"exploring"`
}

type SocialLinks struct {
	GitHub    string `yaml:"github"`
	LinkedIn  string `yaml:"linkedin"`
	Instagram string `yaml:"instagram"`
	Email     string `yaml:"email"`
	Resume    string `yaml:"resume"`
}

type SocialLink struct {
	Label string
	Href  string
	Kind  string // "github" | "linkedin" | "instagram" | "email" | "resume"
}

type Typography struct {
	DefaultFont      string `yaml:"default_font"`
	RecentPostsCount int    `yaml:"recent_posts_count"`
}

type SnoopyConfig struct {
	Repo   string `yaml:"repo"`
	Commit string `yaml:"commit"`
}
