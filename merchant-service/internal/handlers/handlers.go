package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"merchant-service/internal/database/repository"
	"net/http"

	"common/models"
	"common/network"
	"common/network/requests"

	apperrors "common/network/errors"

	"github.com/gorilla/mux"
)

type MerchantHandlers struct {
	repo *repository.MerchantRepository
}

func (handlers *MerchantHandlers) getMerchant(w http.ResponseWriter, r *http.Request) {
	id, err := network.ParseID(r)
	if err != nil || id <= 0 {
		network.RespondError(w, http.StatusBadRequest, "Incorrect id!")
		return
	}

	merchant, err := handlers.repo.GetByID(r.Context(), id)
	if err != nil {
		respondRepoError(w, r, "get merchant", err)
		return
	}

	network.RespondJSON(w, http.StatusOK, merchant.GetDto())
}

func (handlers *MerchantHandlers) getMerchantByAlias(w http.ResponseWriter, r *http.Request) {
	alias, err := network.ParseAlias(r)
	if err != nil {
		network.RespondError(w, http.StatusBadRequest, "Incorrect alias!")
		return
	}

	merchant, err := handlers.repo.GetByAlias(r.Context(), alias)
	if err != nil {
		respondRepoError(w, r, "get merchant by alias", err)
		return
	}

	network.RespondJSON(w, http.StatusOK, merchant.GetDto())
}

func (handlers *MerchantHandlers) createMerchant(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if !network.RequireAdmin(w, r) {
		return
	}

	var req *requests.MerchantCreateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		network.RespondError(w, http.StatusBadRequest, "Incorrect request body!")
		return
	}

	if err := network.Validate.Struct(req); err != nil {
		network.RespondValidationError(w, err)
		return
	}

	id, err := handlers.repo.Create(ctx, req.Alias, req.Config)
	if err != nil {
		respondRepoError(w, r, "create merchant", err)
		return
	}

	network.RespondJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (handlers *MerchantHandlers) deleteMerchant(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	if !network.RequireAdmin(w, r) {
		return
	}

	id, err := network.ParseID(r)
	if err != nil {
		network.RespondError(w, http.StatusBadRequest, "Incorrect id!")
		return
	}

	err = handlers.repo.Delete(ctx, id)
	if err != nil {
		network.RespondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	network.RespondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (handlers *MerchantHandlers) registerRoutes(router *mux.Router) {
	router.HandleFunc("/{id:[0-9]+}", handlers.getMerchant).Methods("GET")
	router.HandleFunc("/alias/{alias}", handlers.getMerchantByAlias).Methods("GET")

	router.HandleFunc("/", handlers.createMerchant).Methods("POST")

	router.HandleFunc("/{id:[0-9]+}", handlers.deleteMerchant).Methods("DELETE")
}

func RegisterUserHandlers(router *mux.Router, repo *repository.MerchantRepository) *MerchantHandlers {
	handlers := MerchantHandlers{
		repo: repo,
	}

	handlers.registerRoutes(router)

	return &handlers
}

func respondRepoError(w http.ResponseWriter, r *http.Request, op string, err error) {
	switch {
	case errors.Is(err, models.ErrNotFound):
		network.RespondError(w, http.StatusNotFound, "Merchant not found!")
	case errors.Is(err, apperrors.ErrMerchantAliasTaken):
		network.RespondError(w, http.StatusConflict, err.Error())
	default:
		slog.ErrorContext(r.Context(), op+" failed", "err", err)
		network.RespondError(w, http.StatusInternalServerError, "Internal error")
	}
}
