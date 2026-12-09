package robokassa

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

type Algorithm string

const (
	MD5    Algorithm = "md5"
	SHA1   Algorithm = "sha1"
	SHA256 Algorithm = "sha256"
	SHA384 Algorithm = "sha384"
	SHA512 Algorithm = "sha512"
)

var (
	ErrBadSignature  = errors.New("robokassa: bad signature")
	ErrBadParam      = errors.New("robokassa: missing or malformed parameter")
	ErrBadAmount     = errors.New("robokassa: bad amount")
	ErrUnknownAlgo   = errors.New("robokassa: unknown hash algorithm")
	ErrNotConfigured = errors.New("robokassa: data not configured")
)

type Config struct {
	Login     string
	Password1 string
	Password2 string
	Algorithm Algorithm
	BaseURL   string
	Test      bool
}

type Payment struct {
	AmountMinor int64
	InvID       int64
	Description string
	Email       string
	Receipt     string
	Extra       map[string]string
}

type Notification struct {
	InvID       int64
	OutSum      string
	AmountMinor int64
	Extra       map[string]string
}

type kv struct{ k, v string }

func (c Config) PayURL(p Payment) (string, error) {
	if c.Login == "" || c.Password1 == "" {
		return "", errors.New("robokassa: login and password1 are required")
	}
	if p.AmountMinor <= 0 || p.InvID <= 0 {
		return "", fmt.Errorf("%w: amount and invoice id must be positive", ErrBadParam)
	}

	outSum := FormatSum(p.AmountMinor)
	inv := strconv.FormatInt(p.InvID, 10)

	receipt := ""
	if p.Receipt != "" {
		receipt = url.QueryEscape(p.Receipt)
	}

	shp := make([]kv, 0, len(p.Extra))
	for k, v := range p.Extra {
		if !strings.HasPrefix(strings.ToLower(k), "shp_") {
			k = "Shp_" + k
		}
		shp = append(shp, kv{k, v})
	}
	sortShp(shp)

	parts := []string{c.Login, outSum, inv}
	if receipt != "" {
		parts = append(parts, receipt)
	}
	parts = append(parts, c.Password1)

	sig, err := c.sign(parts, shp)
	if err != nil {
		return "", err
	}

	q := url.Values{}
	q.Set("MerchantLogin", c.Login)
	q.Set("OutSum", outSum)
	q.Set("InvId", inv)
	q.Set("Description", p.Description)
	q.Set("SignatureValue", sig)
	q.Set("Culture", "ru")
	if receipt != "" {
		q.Set("Receipt", receipt)
	}
	if p.Email != "" {
		q.Set("Email", p.Email)
	}
	if c.Test {
		q.Set("IsTest", "1")
	}
	for _, e := range shp {
		q.Set(e.k, e.v)
	}

	base := c.BaseURL
	if base == "" {
		return "", fmt.Errorf("Base URL is not provided!")
	}

	return base + "?" + q.Encode(), nil
}

func (c Config) VerifyResult(v url.Values) (Notification, error) {
	if c.Password2 == "" {
		return Notification{}, ErrNotConfigured
	}
	return c.verify(v, c.Password2)
}

func (c Config) VerifyRedirect(v url.Values) (Notification, error) {
	if c.Password1 == "" {
		return Notification{}, ErrNotConfigured
	}
	return c.verify(v, c.Password1)
}

func (c Config) verify(v url.Values, password string) (Notification, error) {
	outSum, invRaw, got := v.Get("OutSum"), v.Get("InvId"), v.Get("SignatureValue")
	if outSum == "" || invRaw == "" || got == "" {
		return Notification{}, ErrBadParam
	}

	inv, err := strconv.ParseInt(invRaw, 10, 64)
	if err != nil || inv <= 0 {
		return Notification{}, ErrBadParam
	}

	var shp []kv
	extra := map[string]string{}
	for k := range v {
		if strings.HasPrefix(strings.ToLower(k), "shp_") {
			shp = append(shp, kv{k, v.Get(k)})
			extra[k] = v.Get(k)
		}
	}
	sortShp(shp)

	want, err := c.sign([]string{outSum, invRaw, password}, shp)
	if err != nil {
		return Notification{}, err
	}
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(got)), []byte(want)) != 1 {
		return Notification{}, ErrBadSignature
	}

	minor, err := ParseSum(outSum)
	if err != nil {
		return Notification{}, err
	}

	return Notification{InvID: inv, OutSum: outSum, AmountMinor: minor, Extra: extra}, nil
}

func (c Config) sign(parts []string, shp []kv) (string, error) {
	var h hash.Hash
	switch c.Algorithm {
	case "", MD5:
		h = md5.New()
	case SHA1:
		h = sha1.New()
	case SHA256:
		h = sha256.New()
	case SHA384:
		h = sha512.New384()
	case SHA512:
		h = sha512.New()
	default:
		return "", ErrUnknownAlgo
	}

	items := append([]string(nil), parts...)
	for _, e := range shp {
		items = append(items, e.k+"="+e.v)
	}
	h.Write([]byte(strings.Join(items, ":")))

	return hex.EncodeToString(h.Sum(nil)), nil
}

func sortShp(shp []kv) {
	sort.Slice(shp, func(i, j int) bool {
		a, b := strings.ToLower(shp[i].k), strings.ToLower(shp[j].k)
		if a != b {
			return a < b
		}
		return shp[i].k < shp[j].k
	})
}

func FormatSum(minor int64) string {
	return fmt.Sprintf("%d.%02d", minor/100, minor%100)
}

func ParseSum(s string) (int64, error) {
	whole, frac, _ := strings.Cut(strings.TrimSpace(s), ".")
	if !isDigits(whole) || (frac != "" && !isDigits(frac)) || len(frac) > 6 {
		return 0, ErrBadAmount
	}

	for len(frac) < 2 {
		frac += "0"
	}
	if strings.Trim(frac[2:], "0") != "" {
		return 0, ErrBadAmount
	}

	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > (math.MaxInt64-99)/100 {
		return 0, ErrBadAmount
	}
	cents, _ := strconv.ParseInt(frac[:2], 10, 64)

	return w*100 + cents, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
