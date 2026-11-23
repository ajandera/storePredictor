package utils

// ResPrediction is the response of the prediction endpoints.
type ResPrediction struct {
	Success    bool        `json:"success"`
	Prediction interface{} `json:"prediction"`
}
