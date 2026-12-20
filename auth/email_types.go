package main

type emailChallenge struct {
	Email     string `json:"email"`
	Redirect  string `json:"rd"`
	Nonce     string `json:"nonce"`
	ExpiresAt int64  `json:"exp"`
}

type issuedEmailCode struct {
	Token string
	Code  string
	Nonce string
}

type emailLoginData struct {
	State string
	Error string
}

type emailCodeData struct {
	State     string
	Challenge string
	Email     string
	Error     string
}
