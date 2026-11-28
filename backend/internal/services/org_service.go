package services

import (
	"cohere-stt-backend/internal/models"
	"gorm.io/gorm"
)

type OrgService struct {
	db *gorm.DB
}

func NewOrgService(db *gorm.DB) *OrgService {
	return &OrgService{db: db}
}

func (s *OrgService) CreateOrg(name, description string) (*models.Org, error) {
	org := &models.Org{
		Name:        name,
		Description: description,
	}
	if err := s.db.Create(org).Error; err != nil {
		return nil, err
	}
	return org, nil
}

func (s *OrgService) GetOrgs() ([]models.Org, error) {
	var orgs []models.Org
	if err := s.db.Find(&orgs).Error; err != nil {
		return nil, err
	}
	return orgs, nil
}

func (s *OrgService) GetOrg(id uint) (*models.Org, error) {
	var org models.Org
	if err := s.db.First(&org, id).Error; err != nil {
		return nil, err
	}
	return &org, nil
}

func (s *OrgService) UpdateOrg(id uint, name, description string) (*models.Org, error) {
	var org models.Org
	if err := s.db.First(&org, id).Error; err != nil {
		return nil, err
	}
	org.Name = name
	org.Description = description
	if err := s.db.Save(&org).Error; err != nil {
		return nil, err
	}
	return &org, nil
}

func (s *OrgService) DeleteOrg(id uint) error {
	return s.db.Delete(&models.Org{}, id).Error
}
