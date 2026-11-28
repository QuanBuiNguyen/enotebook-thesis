package services

import (
	"cohere-stt-backend/internal/models"
	"errors"
	"strings"

	"gorm.io/gorm"
)

const defaultMinutesTemplate = "Tom tat trung thuc cuoc hop bang tieng Viet theo dung cau truc sau:\n" +
	"1. QUYET DINH: chi nhung noi dung da chot ro, neu khong co thi ghi 'Khong co'.\n" +
	"2. VIEC CAN LAM: moi dong mot viec theo dang 'Viec: ... | Nguoi phu trach: ... | Han: ...' (thieu thi ghi 'Chua ro').\n" +
	"3. VAN DE TON DONG: nhung viec chua co loi giai, can ban tiep ky sau.\n" +
	"Khong suy dien, khong bia ten nguoi, so lieu, han xu ly."

type SummaryTemplateService struct {
	db *gorm.DB
}

func NewSummaryTemplateService(db *gorm.DB) *SummaryTemplateService {
	return &SummaryTemplateService{db: db}
}

func (s *SummaryTemplateService) Create(userID uint, name, prompt string) (*models.SummaryTemplate, error) {
	name = strings.TrimSpace(name)
	prompt = strings.TrimSpace(prompt)
	if name == "" || prompt == "" {
		return nil, errors.New("ten va prompt mau khong duoc rong")
	}
	tpl := &models.SummaryTemplate{UserID: userID, Name: name, Prompt: prompt}
	return tpl, s.db.Create(tpl).Error
}

func (s *SummaryTemplateService) GetForUser(userID uint) ([]models.SummaryTemplate, error) {
	var list []models.SummaryTemplate
	err := s.db.Where("user_id = ?", userID).Order("is_default DESC, id ASC").Find(&list).Error
	return list, err
}

func (s *SummaryTemplateService) Get(id, userID uint) (*models.SummaryTemplate, error) {
	var tpl models.SummaryTemplate
	if err := s.db.Where("id = ? AND user_id = ?", id, userID).First(&tpl).Error; err != nil {
		return nil, err
	}
	return &tpl, nil
}

func (s *SummaryTemplateService) Update(id, userID uint, name, prompt string) (*models.SummaryTemplate, error) {
	tpl, err := s.Get(id, userID)
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	prompt = strings.TrimSpace(prompt)
	if name == "" || prompt == "" {
		return nil, errors.New("ten va prompt mau khong duoc rong")
	}
	tpl.Name = name
	tpl.Prompt = prompt
	return tpl, s.db.Save(tpl).Error
}

func (s *SummaryTemplateService) Delete(id, userID uint) error {
	return s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&models.SummaryTemplate{}).Error
}

func (s *SummaryTemplateService) GetDefault(userID uint) (*models.SummaryTemplate, error) {
	var tpl models.SummaryTemplate
	err := s.db.Where("user_id = ? AND is_default = ?", userID, true).First(&tpl).Error
	if err == nil {
		return &tpl, nil
	}
	seeded, seedErr := s.Create(userID, "Bien ban hop chuan", defaultMinutesTemplate)
	if seedErr != nil {
		return nil, seedErr
	}
	seeded.IsDefault = true
	if err := s.db.Save(seeded).Error; err != nil {
		return nil, err
	}
	return seeded, nil
}

func (s *SummaryTemplateService) SetDefault(id, userID uint) error {
	if _, err := s.Get(id, userID); err != nil {
		return err
	}
	if err := s.db.Model(&models.SummaryTemplate{}).Where("user_id = ?", userID).Update("is_default", false).Error; err != nil {
		return err
	}
	return s.db.Model(&models.SummaryTemplate{}).Where("id = ? AND user_id = ?", id, userID).Update("is_default", true).Error
}
