package errors

import "errors"

var (
	ErrPasswordsMismatch  = errors.New("passwords do not match")
	ErrTelegramIdTaken    = errors.New("user with such telegram id already exists")
	ErrMerchantAliasTaken = errors.New("merchant with such alias already exists")
)
