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

type CredentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type VerifyDomainRequest struct {
	URL string `json:"url"`
}

type PasswordRequest struct {
	Password string `json:"password"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

type TokenRequest struct {
	Token string `json:"token"`
}

type EmailRequest struct {
	Email string `json:"email"`
}

type ResetRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type TrialRequest struct {
	PlanID string `json:"plan_id"`
}

type SubscribeRequest struct {
	PlanID string `json:"plan_id"`
	Name   string `json:"name"`
	Phone  string `json:"phone"`
	Intent string `json:"intent"`
}
