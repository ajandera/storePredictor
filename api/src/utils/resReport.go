package utils

// ResReport is the response of the report endpoints.
type ResReport struct {
	Success bool   `json:"success"`
	Report  string `json:"report"`
}
