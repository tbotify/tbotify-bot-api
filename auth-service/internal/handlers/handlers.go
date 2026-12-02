package handlers

import (
	"auth-service/internal/grpcclients"

	"github.com/gorilla/mux"
)

type AuthHandlers struct {
	userClient *grpcclients.UserClient
}

func (handlers *AuthHandlers) registerRoutes(router *mux.Router) {
	// router.HandleFunc("/health-check", handlers.healthCheck).Methods("GET")
}

func RegisterAuthHandlers(router *mux.Router, userClient *grpcclients.UserClient) *AuthHandlers {
	handlers := AuthHandlers{
		userClient: userClient,
	}

	handlers.registerRoutes(router)

	return &handlers
}
