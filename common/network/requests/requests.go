package requests

import "common/models"

type MerchantCreateRequest struct {
	Alias  string                `json:"alias" validate:"required,max=128"`
	Config models.MerchantConfig `json:"config"`
}
