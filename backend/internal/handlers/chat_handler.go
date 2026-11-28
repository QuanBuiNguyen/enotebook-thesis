package handlers

import (
	"context"
	"strings"
	"time"

	"cohere-stt-backend/internal/services"

	"github.com/gofiber/fiber/v2"
)

type ChatHandler struct {
	chat *services.MeetingChatService
}

func NewChatHandler(chat *services.MeetingChatService) *ChatHandler {
	return &ChatHandler{chat: chat}
}

func (h *ChatHandler) Ask(c *fiber.Ctx) error {
	var req struct {
		Question string `json:"question"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	if strings.TrimSpace(req.Question) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cau hoi rong"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	ans, err := h.chat.AskCrossMeeting(ctx, currentUserID(c), currentOrgID(c), currentRole(c), req.Question)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
	}
	return c.JSON(ans)
}
