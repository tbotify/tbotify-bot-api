package shop

import "common/robokassa"

type Shop struct {
	MerchantID int64
	Robokassa  robokassa.Config
	ReturnURL  string
}
