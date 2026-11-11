package api

type ResolveRequest struct {
	SiteKey string `json:"site_key"`
	URL     string `json:"url"`
	Version string `json:"v"`
}

type RevalidateRequest struct {
	URL string `json:"url"`
}

type PostPatchRequest struct {
	InFeed *bool `json:"in_feed"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}
