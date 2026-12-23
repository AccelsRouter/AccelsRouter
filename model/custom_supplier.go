package model

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// Supplier is an upstream supplier of model capacity (official APIs, cloud
// resellers, relays). It is unrelated to Vendor, which labels model makers.
// Due diligence fields live on the same row because they are strictly 1:1.
type Supplier struct {
	Id          int    `json:"id"`
	Code        string `json:"code" gorm:"type:varchar(40);uniqueIndex"`
	LegalName   string `json:"legal_name" gorm:"type:varchar(200)"`
	ShortName   string `json:"short_name" gorm:"type:varchar(64)"`
	RegPlace    string `json:"reg_place" gorm:"type:varchar(64)"`
	RegNo       string `json:"reg_no" gorm:"type:varchar(64)"`
	Website     string `json:"website" gorm:"type:varchar(255)"`
	Founded     string `json:"founded" gorm:"type:varchar(16)"`
	BizContact  string `json:"biz_contact" gorm:"type:varchar(255)"`
	TechContact string `json:"tech_contact" gorm:"type:varchar(255)"`
	Status      string `json:"status" gorm:"type:varchar(16);index"`
	Grade       string `json:"grade" gorm:"type:varchar(16)"`
	Owner       string `json:"owner" gorm:"type:varchar(64)"`
	OnboardDate string `json:"onboard_date" gorm:"type:varchar(10)"`
	SignEntity  string `json:"sign_entity" gorm:"type:varchar(16)"`
	// GstApplicable is nil until someone answers the question.
	GstApplicable *bool    `json:"gst_applicable"`
	GstRate       *float64 `json:"gst_rate" gorm:"type:decimal(5,2)"`

	KybStatus       string `json:"kyb_status" gorm:"type:varchar(16)"`
	PromptRetention string `json:"prompt_retention" gorm:"type:varchar(16)"`
	DataRegion      string `json:"data_region" gorm:"type:varchar(128)"`
	DpaSigned       *bool  `json:"dpa_signed"`
	Certifications  string `json:"certifications" gorm:"type:varchar(255)"`
	NextReviewDate  string `json:"next_review_date" gorm:"type:varchar(10)"`

	Remark string `json:"remark" gorm:"type:text"`

	CreatedBy   int            `json:"created_by"`
	UpdatedBy   int            `json:"updated_by"`
	CreatedTime int64          `json:"created_time" gorm:"type:bigint"`
	UpdatedTime int64          `json:"updated_time" gorm:"type:bigint"`
	DeletedAt   gorm.DeletedAt `json:"-" gorm:"index"`
	// OwnerId is the admin responsible for the supplier; Owner keeps their
	// name as a snapshot (and the free text of records saved before).
	OwnerId int `json:"owner_id" gorm:"index"`
}

// SupplierModel is one model channel a supplier offers. DiscountPct is the
// share of the list price paid, so 75 means 75% of list price.
type SupplierModel struct {
	Id          int      `json:"id"`
	SupplierId  int      `json:"supplier_id" gorm:"index"`
	ModelName   string   `json:"model_name" gorm:"type:varchar(128);index"`
	Variant     string   `json:"variant" gorm:"type:varchar(64)"`
	Source      string   `json:"source" gorm:"type:varchar(24)"`
	DiscountPct *float64 `json:"discount_pct" gorm:"type:decimal(6,2)"`
	Concurrency *int     `json:"concurrency"`
	Enabled     bool     `json:"enabled"`
	// Tested is ticked by hand once the team has verified the model against
	// the supplier. Nothing derives it from traffic.
	Tested bool   `json:"tested" gorm:"not null;default:false"`
	Remark string `json:"remark" gorm:"type:varchar(255)"`
	Sort   int    `json:"sort"`
	// ChannelId is the bound channel the row was pulled from, 0 when typed in.
	ChannelId int `json:"channel_id" gorm:"index"`
	// AvailableQuantity is how much of the model the supplier can still
	// deliver, in whatever unit the team records it in. Nil when unknown.
	AvailableQuantity *float64 `json:"available_quantity" gorm:"type:decimal(18,2)"`
}

const (
	SupplierStatusPotential  = "potential"
	SupplierStatusEvaluating = "evaluating"
	SupplierStatusTrial      = "trial"
	SupplierStatusSigning    = "signing"
	SupplierStatusActive     = "active"
	SupplierStatusWatch      = "watch"
	SupplierStatusSuspended  = "suspended"
	SupplierStatusTerminated = "terminated"
)

// supplierGstRatePct is the GST rate charged when a supplier charges GST.
const supplierGstRatePct = 9

var (
	supplierStatuses         = []string{SupplierStatusPotential, SupplierStatusEvaluating, SupplierStatusTrial, SupplierStatusSigning, SupplierStatusActive, SupplierStatusWatch, SupplierStatusSuspended, SupplierStatusTerminated}
	supplierGrades           = []string{"strategic", "core", "backup", "temporary"}
	supplierSignEntities     = []string{"sg", "hk", "cn"}
	supplierKybStatuses      = []string{"complete", "partial", "none"}
	supplierPromptRetentions = []string{"none", "le_30d", "long_term", "unknown"}
	supplierModelSources     = []string{"official", "official_key", "cloud_resale", "self_hosted", "third_party_relay", "account_pool", "mixed_pool"}
)

// supplierInvalid is a request error the web console can translate.
func supplierInvalid(key string, params ...map[string]any) error {
	return common.NewMessage(key, params...)
}

func checkSupplierEnum(field, value string, allowed []string) error {
	if value == "" || slices.Contains(allowed, value) {
		return nil
	}
	return supplierInvalid("Invalid value for {{field}}", map[string]any{"field": field})
}

func checkSupplierDate(field, value string) error {
	if value == "" {
		return nil
	}
	if len(value) != 10 || value[4] != '-' || value[7] != '-' {
		return supplierInvalid("Invalid value for {{field}}", map[string]any{"field": field})
	}
	return nil
}

func roundHundredths(value *float64) *float64 {
	if value == nil {
		return nil
	}
	rounded := math.Round(*value*100) / 100
	return &rounded
}

// normalize trims text, validates enums and dates, and clears values that the
// current answers make meaningless.
func (s *Supplier) normalize() error {
	for _, field := range []*string{&s.LegalName, &s.ShortName, &s.RegPlace, &s.RegNo, &s.Website, &s.Founded, &s.BizContact, &s.TechContact, &s.Owner, &s.DataRegion, &s.Certifications} {
		*field = strings.TrimSpace(*field)
	}
	checks := []error{
		checkSupplierEnum("status", s.Status, supplierStatuses),
		checkSupplierEnum("grade", s.Grade, supplierGrades),
		checkSupplierEnum("sign_entity", s.SignEntity, supplierSignEntities),
		checkSupplierEnum("kyb_status", s.KybStatus, supplierKybStatuses),
		checkSupplierEnum("prompt_retention", s.PromptRetention, supplierPromptRetentions),
		checkSupplierDate("onboard_date", s.OnboardDate),
		checkSupplierDate("next_review_date", s.NextReviewDate),
	}
	for _, err := range checks {
		if err != nil {
			return err
		}
	}
	if s.Status == "" {
		s.Status = SupplierStatusPotential
	}
	// GST is a yes/no answer at the Singapore rate; the rate is stored so a
	// later rate change does not rewrite what existing records said.
	s.GstRate = nil
	if s.GstApplicable != nil && *s.GstApplicable {
		rate := float64(supplierGstRatePct)
		s.GstRate = &rate
	}
	return nil
}

func normalizeSupplierModels(models []SupplierModel) ([]SupplierModel, error) {
	result := make([]SupplierModel, 0, len(models))
	for _, m := range models {
		m.ModelName = strings.TrimSpace(m.ModelName)
		m.Variant = strings.TrimSpace(m.Variant)
		m.Remark = strings.TrimSpace(m.Remark)
		blank := m.ModelName == "" && m.Variant == "" && m.Source == "" && m.DiscountPct == nil && m.Concurrency == nil && m.Remark == "" && m.AvailableQuantity == nil
		if blank {
			continue
		}
		if err := checkSupplierEnum("source", m.Source, supplierModelSources); err != nil {
			return nil, err
		}
		m.DiscountPct = roundHundredths(m.DiscountPct)
		if m.DiscountPct != nil && (*m.DiscountPct <= 0 || *m.DiscountPct > 1000) {
			return nil, supplierInvalid("Invalid value for {{field}}", map[string]any{"field": "discount_pct"})
		}
		if m.AvailableQuantity != nil {
			if math.IsNaN(*m.AvailableQuantity) || math.IsInf(*m.AvailableQuantity, 0) || *m.AvailableQuantity < 0 {
				return nil, supplierInvalid("Invalid value for {{field}}", map[string]any{"field": "available_quantity"})
			}
			m.AvailableQuantity = roundHundredths(m.AvailableQuantity)
		}
		if m.Concurrency != nil && *m.Concurrency < 0 {
			return nil, supplierInvalid("Invalid value for {{field}}", map[string]any{"field": "limits"})
		}
		m.Sort = len(result)
		result = append(result, m)
	}
	return result, nil
}

// SupplierMissingFields lists the required answers that are still empty. Keys
// are field names; model rows use "models.<row>.<field>" with 1-based rows and
// contract fields use "contract.<field>". Saving never fails on these: the
// list only marks the record as incomplete.
func SupplierMissingFields(s *Supplier, models []SupplierModel, current *SupplierContract) []string {
	missing := make([]string, 0)
	required := []struct {
		key   string
		empty bool
	}{
		{"legal_name", s.LegalName == ""},
		{"short_name", s.ShortName == ""},
		{"biz_contact", s.BizContact == ""},
		{"status", s.Status == ""},
		{"owner", s.OwnerId == 0 && s.Owner == ""},
		{"sign_entity", s.SignEntity == ""},
		{"gst_applicable", s.GstApplicable == nil},
	}
	for _, field := range required {
		if field.empty {
			missing = append(missing, field.key)
		}
	}
	if len(models) == 0 {
		missing = append(missing, "models")
	}
	for i, m := range models {
		row := strconv.Itoa(i + 1)
		if m.ModelName == "" {
			missing = append(missing, "models."+row+".model_name")
		}
		if m.Variant == "" {
			missing = append(missing, "models."+row+".variant")
		}
		if m.Source == "" {
			missing = append(missing, "models."+row+".source")
		}
		if m.DiscountPct == nil {
			missing = append(missing, "models."+row+".discount_pct")
		}
	}
	if current == nil {
		return append(missing, "contract")
	}
	return append(missing, current.MissingFields()...)
}

// SupplierListItem is a row of the supplier table.
type SupplierListItem struct {
	Supplier
	ModelCount   int               `json:"model_count"`
	ModelNames   []string          `json:"model_names"`
	Current      *SupplierContract `json:"current_contract"`
	MissingCount int               `json:"missing_count"`
	LowBalance   bool              `json:"low_balance"`
}

type SupplierDetail struct {
	Supplier
	Models        []SupplierModel       `json:"models"`
	Contracts     []SupplierContract    `json:"contracts"`
	Attachments   []SupplierAttachment  `json:"attachments"`
	MissingFields []string              `json:"missing_fields"`
	Channels      []SupplierChannelView `json:"channels"`
}

type SupplierStats struct {
	Total      int `json:"total"`
	Active     int `json:"active"`
	ModelCount int `json:"model_count"`
	LowBalance int `json:"low_balance"`
	Incomplete int `json:"incomplete"`
}

func supplierKeywordQuery(query *gorm.DB, keyword string) *gorm.DB {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if keyword == "" {
		return query
	}
	like := "%" + keyword + "%"
	modelSuppliers := DB.Model(&SupplierModel{}).Select("supplier_id").Where("LOWER(model_name) LIKE ?", like)
	return query.Where("LOWER(legal_name) LIKE ? OR LOWER(short_name) LIKE ? OR LOWER(code) LIKE ? OR id IN (?)", like, like, like, modelSuppliers)
}

func loadSupplierModels(ids []int) (map[int][]SupplierModel, error) {
	result := make(map[int][]SupplierModel, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var models []SupplierModel
	if err := DB.Where("supplier_id IN ?", ids).Order("supplier_id asc, sort asc, id asc").Find(&models).Error; err != nil {
		return nil, err
	}
	for _, m := range models {
		result[m.SupplierId] = append(result[m.SupplierId], m)
	}
	return result, nil
}

func loadCurrentContracts(ids []int) (map[int]*SupplierContract, error) {
	result := make(map[int]*SupplierContract, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var contracts []SupplierContract
	if err := DB.Where("supplier_id IN ? AND is_current = ?", ids, true).Find(&contracts).Error; err != nil {
		return nil, err
	}
	for i := range contracts {
		result[contracts[i].SupplierId] = &contracts[i]
	}
	return result, nil
}

func buildSupplierListItems(suppliers []Supplier) ([]SupplierListItem, error) {
	ids := make([]int, 0, len(suppliers))
	for _, s := range suppliers {
		ids = append(ids, s.Id)
	}
	models, err := loadSupplierModels(ids)
	if err != nil {
		return nil, err
	}
	currents, err := loadCurrentContracts(ids)
	if err != nil {
		return nil, err
	}
	items := make([]SupplierListItem, 0, len(suppliers))
	for i := range suppliers {
		s := suppliers[i]
		names := make([]string, 0, len(models[s.Id]))
		for _, m := range models[s.Id] {
			if m.ModelName != "" {
				names = append(names, m.ModelName)
			}
		}
		current := currents[s.Id]
		items = append(items, SupplierListItem{
			Supplier:     s,
			ModelCount:   len(models[s.Id]),
			ModelNames:   names,
			Current:      current,
			MissingCount: len(SupplierMissingFields(&s, models[s.Id], current)),
			LowBalance:   current != nil && current.LowBalance(),
		})
	}
	return items, nil
}

func SearchSuppliers(keyword, status string, startIdx, pageSize int) ([]SupplierListItem, int64, error) {
	query := supplierKeywordQuery(DB.Model(&Supplier{}), keyword)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var suppliers []Supplier
	if err := query.Order("id desc").Offset(startIdx).Limit(pageSize).Find(&suppliers).Error; err != nil {
		return nil, 0, err
	}
	items, err := buildSupplierListItems(suppliers)
	return items, total, err
}

// GetSupplierStats scans every supplier; the table is a hand-maintained
// register expected to stay in the hundreds of rows.
func GetSupplierStats() (SupplierStats, error) {
	var suppliers []Supplier
	if err := DB.Find(&suppliers).Error; err != nil {
		return SupplierStats{}, err
	}
	items, err := buildSupplierListItems(suppliers)
	if err != nil {
		return SupplierStats{}, err
	}
	stats := SupplierStats{Total: len(items)}
	modelNames := map[string]struct{}{}
	for _, item := range items {
		if item.Status == SupplierStatusActive {
			stats.Active++
		}
		if item.LowBalance {
			stats.LowBalance++
		}
		if item.MissingCount > 0 {
			stats.Incomplete++
		}
		for _, name := range item.ModelNames {
			modelNames[name] = struct{}{}
		}
	}
	stats.ModelCount = len(modelNames)
	return stats, nil
}

func GetSupplierDetail(id int) (*SupplierDetail, error) {
	var s Supplier
	if err := DB.First(&s, id).Error; err != nil {
		return nil, err
	}
	detail := &SupplierDetail{Supplier: s}
	if err := DB.Where("supplier_id = ?", id).Order("sort asc, id asc").Find(&detail.Models).Error; err != nil {
		return nil, err
	}
	if err := DB.Where("supplier_id = ?", id).Order("id desc").Find(&detail.Contracts).Error; err != nil {
		return nil, err
	}
	contractIds := make([]int, 0, len(detail.Contracts))
	var current *SupplierContract
	for i := range detail.Contracts {
		contractIds = append(contractIds, detail.Contracts[i].Id)
		if detail.Contracts[i].IsCurrent {
			current = &detail.Contracts[i]
		}
	}
	if err := fillSupplierContractModels(DB, detail.Contracts); err != nil {
		return nil, err
	}
	channels, err := listSupplierChannels(id)
	if err != nil {
		return nil, err
	}
	detail.Channels = channels
	attachments, err := listSupplierAttachments(id, contractIds)
	if err != nil {
		return nil, err
	}
	detail.Attachments = attachments
	detail.MissingFields = SupplierMissingFields(&detail.Supplier, detail.Models, current)
	return detail, nil
}

// supplierEditableFields copies the fields a client may set.
func supplierEditableFields(dst *Supplier, src *Supplier) {
	dst.LegalName, dst.ShortName, dst.RegPlace, dst.RegNo = src.LegalName, src.ShortName, src.RegPlace, src.RegNo
	dst.Website, dst.Founded, dst.BizContact, dst.TechContact = src.Website, src.Founded, src.BizContact, src.TechContact
	dst.Status, dst.Grade, dst.Owner, dst.OwnerId, dst.OnboardDate = src.Status, src.Grade, src.Owner, src.OwnerId, src.OnboardDate
	dst.SignEntity, dst.GstApplicable, dst.GstRate = src.SignEntity, src.GstApplicable, src.GstRate
	dst.KybStatus, dst.PromptRetention, dst.DataRegion, dst.DpaSigned = src.KybStatus, src.PromptRetention, src.DataRegion, src.DpaSigned
	dst.Certifications, dst.NextReviewDate, dst.Remark = src.Certifications, src.NextReviewDate, src.Remark
}

// syncSupplierModels makes the supplier's model rows match models. Rows that
// carry the id of one of the supplier's rows are updated in place, so the
// contracts that cover them stay linked; other rows are inserted, and rows
// no longer listed are deleted together with their contract links.
func syncSupplierModels(tx *gorm.DB, supplierID int, models []SupplierModel) error {
	var existingIDs []int
	if err := tx.Model(&SupplierModel{}).Where("supplier_id = ?", supplierID).Pluck("id", &existingIDs).Error; err != nil {
		return err
	}
	kept := map[int]bool{}
	editable := []string{"model_name", "variant", "source", "discount_pct", "concurrency", "enabled", "tested", "remark", "sort", "channel_id", "available_quantity"}
	for i := range models {
		m := &models[i]
		m.SupplierId = supplierID
		if m.Id > 0 && slices.Contains(existingIDs, m.Id) && !kept[m.Id] {
			kept[m.Id] = true
			if err := tx.Model(&SupplierModel{Id: m.Id}).Select(editable).Updates(m).Error; err != nil {
				return err
			}
			continue
		}
		m.Id = 0
		if err := tx.Create(m).Error; err != nil {
			return err
		}
	}
	removed := make([]int, 0)
	for _, id := range existingIDs {
		if !kept[id] {
			removed = append(removed, id)
		}
	}
	if len(removed) == 0 {
		return nil
	}
	if err := tx.Where("supplier_model_id IN ?", removed).Delete(&SupplierContractModel{}).Error; err != nil {
		return err
	}
	return tx.Where("id IN ?", removed).Delete(&SupplierModel{}).Error
}

// GetSupplierModels returns a supplier's model rows in the order the archive
// shows them.
func GetSupplierModels(supplierID int) ([]SupplierModel, error) {
	models := make([]SupplierModel, 0)
	err := DB.Where("supplier_id = ?", supplierID).Order("sort asc, id asc").Find(&models).Error
	return models, err
}

// SupplierModelExportRow is one supplier's model row together with the supplier
// it belongs to, for the export of the whole archive.
type SupplierModelExportRow struct {
	SupplierCode      string   `json:"supplier_code"`
	SupplierName      string   `json:"supplier_name"`
	ModelName         string   `json:"model_name"`
	Variant           string   `json:"variant"`
	Source            string   `json:"source"`
	AvailableQuantity *float64 `json:"available_quantity"`
	ChannelId         int      `json:"channel_id"`
	ChannelName       string   `json:"channel_name"`
	DiscountPct       *float64 `json:"discount_pct"`
	Concurrency       *int     `json:"concurrency"`
	Enabled           bool     `json:"enabled"`
	Tested            bool     `json:"tested"`
	Remark            string   `json:"remark"`
}

// ExportSupplierModels lists every model row of the suppliers the keyword and
// status select, in the order the archive lists them. It takes the same filters
// as SearchSuppliers, so the file holds what the list shows.
func ExportSupplierModels(keyword, status string) ([]SupplierModelExportRow, error) {
	query := supplierKeywordQuery(DB.Model(&Supplier{}), keyword)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var suppliers []Supplier
	if err := query.Order("id desc").Find(&suppliers).Error; err != nil {
		return nil, err
	}
	ids := make([]int, 0, len(suppliers))
	for _, s := range suppliers {
		ids = append(ids, s.Id)
	}
	models, err := loadSupplierModels(ids)
	if err != nil {
		return nil, err
	}
	channelIDs := make([]int, 0)
	for _, rows := range models {
		for _, m := range rows {
			if m.ChannelId > 0 {
				channelIDs = append(channelIDs, m.ChannelId)
			}
		}
	}
	channelNames, err := supplierChannelNames(channelIDs)
	if err != nil {
		return nil, err
	}
	rows := make([]SupplierModelExportRow, 0)
	for _, s := range suppliers {
		for _, m := range models[s.Id] {
			rows = append(rows, SupplierModelExportRow{
				SupplierCode:      s.Code,
				SupplierName:      s.ShortName,
				ModelName:         m.ModelName,
				Variant:           m.Variant,
				Source:            m.Source,
				AvailableQuantity: m.AvailableQuantity,
				ChannelId:         m.ChannelId,
				ChannelName:       channelNames[m.ChannelId],
				DiscountPct:       m.DiscountPct,
				Concurrency:       m.Concurrency,
				Enabled:           m.Enabled,
				Tested:            m.Tested,
				Remark:            m.Remark,
			})
		}
	}
	return rows, nil
}

// supplierChannelNames resolves the channels a model list refers to, so an
// export can name them without a join per row.
func supplierChannelNames(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	var channels []Channel
	if err := DB.Select("id", "name").Where("id IN ?", ids).Find(&channels).Error; err != nil {
		return nil, err
	}
	for _, channel := range channels {
		names[channel.Id] = channel.Name
	}
	return names, nil
}

// SupplierModelChangeKind says what happened to one row of a supplier's model
// list.
type SupplierModelChangeKind string

const (
	SupplierModelAdded    SupplierModelChangeKind = "added"
	SupplierModelRemoved  SupplierModelChangeKind = "removed"
	SupplierModelRepriced SupplierModelChangeKind = "repriced"
)

// SupplierModelChange is one row a save added, removed or repriced. Discounts
// are the share of the list price paid, as in SupplierModel.DiscountPct:
// OldDiscount is empty for an added row and NewDiscount for a removed one.
type SupplierModelChange struct {
	Kind        SupplierModelChangeKind
	Name        string
	Variant     string
	OldDiscount *float64
	NewDiscount *float64
}

// SupplierModelDiff lists what changed between two versions of a supplier's
// model list, matched by row id: a row with an id only in after was added, an id
// only in before was removed, and a row whose discount differs was repriced.
// Edits to other fields are not reported.
func SupplierModelDiff(before, after []SupplierModel) []SupplierModelChange {
	previous := make(map[int]SupplierModel, len(before))
	for _, m := range before {
		previous[m.Id] = m
	}
	changes := make([]SupplierModelChange, 0)
	kept := make(map[int]bool, len(after))
	for _, m := range after {
		kept[m.Id] = true
		old, existed := previous[m.Id]
		switch {
		case !existed:
			changes = append(changes, SupplierModelChange{Kind: SupplierModelAdded, Name: m.ModelName, Variant: m.Variant, NewDiscount: m.DiscountPct})
		case !sameSupplierDiscount(old.DiscountPct, m.DiscountPct):
			changes = append(changes, SupplierModelChange{Kind: SupplierModelRepriced, Name: m.ModelName, Variant: m.Variant, OldDiscount: old.DiscountPct, NewDiscount: m.DiscountPct})
		}
	}
	for _, m := range before {
		if !kept[m.Id] {
			changes = append(changes, SupplierModelChange{Kind: SupplierModelRemoved, Name: m.ModelName, Variant: m.Variant, OldDiscount: m.DiscountPct})
		}
	}
	return changes
}

// sameSupplierDiscount reports whether two stored discounts are the same to the
// two decimals the column keeps.
func sameSupplierDiscount(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return math.Abs(*a-*b) < 0.005
}

// resolveSupplierOwner stores the name of the chosen admin with the record,
// so lists read without a join and the name survives the account's removal.
func resolveSupplierOwner(tx *gorm.DB, s *Supplier) error {
	if s.OwnerId <= 0 {
		s.OwnerId = 0
		return nil
	}
	var user User
	err := tx.Select("id", "username", "display_name", "role").Where("id = ? AND role >= ?", s.OwnerId, common.RoleAdminUser).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return supplierInvalid("Invalid value for {{field}}", map[string]any{"field": "owner_id"})
	}
	if err != nil {
		return err
	}
	s.Owner = BdUserName(&user)
	return nil
}

// CreateSupplier saves a supplier and its models in one transaction. The code
// is derived from the generated id so it never repeats. A purchase lead of
// the same name is opened in the BD summary when there is none yet.
func CreateSupplier(input *Supplier, models []SupplierModel, operatorID int) (*Supplier, error) {
	s := &Supplier{}
	supplierEditableFields(s, input)
	if err := s.normalize(); err != nil {
		return nil, err
	}
	normalizedModels, err := normalizeSupplierModels(models)
	if err != nil {
		return nil, err
	}
	// Read before the transaction: on SQLite a read on the global handle
	// would wait on the open write transaction.
	knownModels, err := supplierBdModelNames()
	if err != nil {
		return nil, err
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		if err := resolveSupplierOwner(tx, s); err != nil {
			return err
		}
		company, created, err := supplierBdCompany(tx, s)
		if err != nil {
			return err
		}
		code := ""
		if company != nil {
			if err := checkSupplierCodeFree(tx, company.Code, 0); err != nil {
				return err
			}
			code = company.Code
		}
		if err := insertSupplier(tx, s, normalizedModels, code, operatorID); err != nil {
			return err
		}
		if !created {
			return nil
		}
		return createBdLeadForSupplier(tx, s, company, normalizedModels, knownModels, operatorID)
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// insertSupplier stores a normalized supplier with its models under code,
// the BD supplier company code. A record without any name has no company;
// it is numbered V001… from its id instead. It does not touch the BD summary.
func insertSupplier(tx *gorm.DB, s *Supplier, models []SupplierModel, code string, operatorID int) error {
	now := common.GetTimestamp()
	s.CreatedBy, s.UpdatedBy, s.CreatedTime, s.UpdatedTime = operatorID, operatorID, now, now
	s.Code = code
	if code == "" {
		// A unique placeholder until the id is known.
		s.Code = "p-" + common.GetUUID()
	}
	if err := tx.Create(s).Error; err != nil {
		return err
	}
	if code == "" {
		s.Code = fmt.Sprintf("V%03d", s.Id)
		if err := tx.Model(&Supplier{}).Where("id = ?", s.Id).Update("code", s.Code).Error; err != nil {
			return err
		}
	}
	return syncSupplierModels(tx, s.Id, models)
}

// UpdateSupplier replaces the editable fields and the whole model list and
// returns the record as it was before the change.
func UpdateSupplier(id int, input *Supplier, models []SupplierModel, operatorID int) (before *Supplier, after *Supplier, err error) {
	normalizedModels, err := normalizeSupplierModels(models)
	if err != nil {
		return nil, nil, err
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		var current Supplier
		if err := lockForUpdate(tx).First(&current, id).Error; err != nil {
			return err
		}
		previous := current
		supplierEditableFields(&current, input)
		if err := current.normalize(); err != nil {
			return err
		}
		// An unchanged owner keeps the stored name even if that account is
		// no longer an admin.
		if current.OwnerId != previous.OwnerId {
			if err := resolveSupplierOwner(tx, &current); err != nil {
				return err
			}
		} else if current.OwnerId > 0 {
			current.Owner = previous.Owner
		}
		current.UpdatedBy, current.UpdatedTime = operatorID, common.GetTimestamp()
		if err := tx.Model(&Supplier{Id: id}).Select("*").Omit("id", "code", "created_by", "created_time", "deleted_at").Updates(&current).Error; err != nil {
			return err
		}
		if err := syncSupplierModels(tx, id, normalizedModels); err != nil {
			return err
		}
		before, after = &previous, &current
		return nil
	})
	return before, after, err
}

// supplierModelEditableFields are the columns a single-row edit may change. The
// channel binding and the sort order belong to the channel sync, not to this
// form.
var supplierModelEditableFields = []string{"model_name", "variant", "source", "discount_pct", "concurrency", "enabled", "tested", "remark", "available_quantity"}

// UpdateSupplierModel replaces the editable fields of one row of a supplier's
// model list, so an operator can correct a single row without saving the whole
// supplier form. The row must belong to the supplier.
func UpdateSupplierModel(supplierID, modelID int, input *SupplierModel) (before *SupplierModel, after *SupplierModel, err error) {
	normalized, err := normalizeSupplierModels([]SupplierModel{*input})
	if err != nil {
		return nil, nil, err
	}
	if len(normalized) == 0 || normalized[0].ModelName == "" {
		return nil, nil, supplierInvalid("Invalid value for {{field}}", map[string]any{"field": "model_name"})
	}
	next := normalized[0]
	err = DB.Transaction(func(tx *gorm.DB) error {
		var current SupplierModel
		if err := lockForUpdate(tx).Where("id = ? AND supplier_id = ?", modelID, supplierID).First(&current).Error; err != nil {
			return err
		}
		previous := current
		current.ModelName, current.Variant, current.Source = next.ModelName, next.Variant, next.Source
		current.DiscountPct, current.Concurrency = next.DiscountPct, next.Concurrency
		current.Enabled, current.Tested, current.Remark = next.Enabled, next.Tested, next.Remark
		current.AvailableQuantity = next.AvailableQuantity
		if err := tx.Model(&SupplierModel{Id: modelID}).Select(supplierModelEditableFields).Updates(&current).Error; err != nil {
			return err
		}
		before, after = &previous, &current
		return nil
	})
	return before, after, err
}

// DeleteSupplier soft-deletes the supplier. Contract numbers stay taken.
func DeleteSupplier(id int) (*Supplier, error) {
	var s Supplier
	if err := DB.First(&s, id).Error; err != nil {
		return nil, err
	}
	// Free its channels so they can be bound to another supplier.
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("supplier_id = ?", id).Delete(&SupplierChannel{}).Error; err != nil {
			return err
		}
		// The code is the BD company code; free it so a record of the same
		// name can be created again.
		if err := tx.Model(&Supplier{}).Where("id = ?", id).Update("code", fmt.Sprintf("%s~%d", s.Code, id)).Error; err != nil {
			return err
		}
		return tx.Delete(&Supplier{}, id).Error
	})
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// SupplierAuditChanges compares two versions of a supplier record (supplier
// or contract) for the audit log by their JSON fields. Contact details are
// reported as changed without their values.
func SupplierAuditChanges(before, after any) map[string]any {
	changes := map[string]any{}
	var oldValues, newValues map[string]any
	oldJSON, err := common.Marshal(before)
	if err != nil {
		return changes
	}
	newJSON, err := common.Marshal(after)
	if err != nil {
		return changes
	}
	if common.Unmarshal(oldJSON, &oldValues) != nil || common.Unmarshal(newJSON, &newValues) != nil {
		return changes
	}
	for key, newValue := range newValues {
		if key == "updated_by" || key == "updated_time" {
			continue
		}
		oldValue := oldValues[key]
		if fmt.Sprint(oldValue) == fmt.Sprint(newValue) {
			continue
		}
		if key == "biz_contact" || key == "tech_contact" {
			changes[key] = "changed"
			continue
		}
		changes[key] = map[string]any{"from": oldValue, "to": newValue}
	}
	return changes
}
