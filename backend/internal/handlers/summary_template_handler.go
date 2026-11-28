package handlers

import (
	"cohere-stt-backend/internal/models"
	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

type SummaryTemplateHandler struct {
	service *services.SummaryTemplateService
}

func NewSummaryTemplateHandler(service *services.SummaryTemplateService) *SummaryTemplateHandler {
	return &SummaryTemplateHandler{service: service}
}

func (h *SummaryTemplateHandler) List(c *fiber.Ctx) error {
	list, err := h.service.GetForUser(getUserIDFromLocals(c))
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	if list == nil {
		list = []models.SummaryTemplate{}
	}
	return c.JSON(list)
}

func (h *SummaryTemplateHandler) Create(c *fiber.Ctx) error {
	var req struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	created, err := h.service.Create(getUserIDFromLocals(c), req.Name, req.Prompt)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(created)
}

func (h *SummaryTemplateHandler) Update(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	var req struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	updated, err := h.service.Update(id, getUserIDFromLocals(c), req.Name, req.Prompt)
	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(updated)
}

func (h *SummaryTemplateHandler) Delete(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.service.Delete(id, getUserIDFromLocals(c)); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (h *SummaryTemplateHandler) SetDefault(c *fiber.Ctx) error {
	id, err := parseIDParam(c)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if err := h.service.SetDefault(id, getUserIDFromLocals(c)); err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(fiber.Map{"status": "ok"})
}
