package utils

import (
	"api-gateway/internal/proxy"
	"log"
)

var (
	Actions = []string{"PUT", "POST", "DELETE", "PATCH", "OPTIONS"}
)

type Service struct {
	URL   string
	Alias string
	Name  string
}

type ServiceProvider struct {
}

func (provider ServiceProvider) RegisterService(service Service, router *proxy.Router) {
	if err := router.RegisterService(service.Alias, service.URL, Actions); err != nil {
		log.Fatalf("Failed to register service %s: %v", service.Name, err)
	}
}
