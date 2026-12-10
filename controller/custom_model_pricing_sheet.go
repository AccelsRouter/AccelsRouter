// Fork-only: spreadsheet (.xlsx / .csv) export and parse helpers for
// configuring reseller models/wholesale ratios (admin) and customer
// models/retail discounts (reseller).
package controller

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

const (
	maxModelPricingSheetBytes      = 5 << 20 // 5 MB
	maxModelPricingSheetExportRows = 10000
)

type modelPricingSheetRow struct {
	Row             int    `json:"row,omitempty"`
	ModelName       string `json:"model_name"`
	Ratio           string `json:"ratio,omitempty"`
	DailySpendUSD   string `json:"daily_spend_usd,omitempty"`
	MonthlySpendUSD string `json:"monthly_spend_usd,omitempty"`
	MaxConcurrency  string `json:"max_concurrency,omitempty"`
	RPM             string `json:"rpm,omitempty"`
	TPM             string `json:"tpm,omitempty"`
}

type modelPricingSheetError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

var modelPricingSheetHeaders = []string{
	"model_name",
	"ratio",
	"daily_spend_usd",
	"monthly_spend_usd",
	"max_concurrency",
	"rpm",
	"tpm",
}

// ExportModelPricingSheet — POST /api/admin/organizations/model-pricing-sheet/export
// and POST /api/reseller/model-pricing-sheet/export.
// Exports the given model/ratio/limit rows (or a sample template when empty) as .xlsx.
func ExportModelPricingSheet(c *gin.Context) {
	var req struct {
		Rows []modelPricingSheetRow `json:"rows"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && err != io.EOF {
		common.ApiError(c, err)
		return
	}
	rows := req.Rows
	if len(rows) > maxModelPricingSheetExportRows {
		common.ApiErrorMsg(c, fmt.Sprintf("Cannot export more than %d rows", maxModelPricingSheetExportRows))
		return
	}
	if len(rows) == 0 {
		rows = []modelPricingSheetRow{
			{ModelName: "gpt-5.2", Ratio: "0.85"},
			{ModelName: "claude-sonnet-4-6", Ratio: "0.9"},
		}
	}
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for idx, header := range modelPricingSheetHeaders {
		cell, _ := excelize.CoordinatesToCellName(idx+1, 1)
		_ = f.SetCellValue(sheet, cell, header)
	}
	_ = f.SetCellStyle(sheet, "A1", "G1", bold)
	_ = f.SetColWidth(sheet, "A", "A", 34)
	_ = f.SetColWidth(sheet, "B", "G", 18)
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})

	for i, r := range rows {
		rowNum := i + 2
		vals := []string{
			strings.TrimSpace(r.ModelName),
			strings.TrimSpace(r.Ratio),
			strings.TrimSpace(r.DailySpendUSD),
			strings.TrimSpace(r.MonthlySpendUSD),
			strings.TrimSpace(r.MaxConcurrency),
			strings.TrimSpace(r.RPM),
			strings.TrimSpace(r.TPM),
		}
		for col, val := range vals {
			if val == "" {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(col+1, rowNum)
			_ = f.SetCellValue(sheet, cell, val)
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		common.ApiError(c, err)
		return
	}
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", `attachment; filename="model-pricing.xlsx"`)
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", buf.Bytes())
}

// ResellerExportModelPricingSheet wraps ExportModelPricingSheet with a
// reseller-admin identity check for /api/reseller/*.
func ResellerExportModelPricingSheet(c *gin.Context) {
	if _, ok := callerReseller(c); !ok {
		return
	}
	ExportModelPricingSheet(c)
}

// ResellerParseModelPricingSheet wraps ParseModelPricingSheet with a
// reseller-admin identity check for /api/reseller/*.
func ResellerParseModelPricingSheet(c *gin.Context) {
	if _, ok := callerReseller(c); !ok {
		return
	}
	ParseModelPricingSheet(c)
}

// ParseModelPricingSheet — POST /api/admin/organizations/model-pricing-sheet/parse
// and POST /api/reseller/model-pricing-sheet/parse.
// Parses an uploaded .xlsx or .csv file into structured model/ratio/limit rows.
func ParseModelPricingSheet(c *gin.Context) {
	fh, err := c.FormFile("file")
	if err != nil {
		common.ApiErrorMsg(c, "Please upload an .xlsx or .csv file")
		return
	}
	if fh.Size > maxModelPricingSheetBytes {
		common.ApiErrorMsg(c, "File exceeds the 5 MB limit")
		return
	}
	file, err := fh.Open()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	defer file.Close()

	raw, err := io.ReadAll(io.LimitReader(file, maxModelPricingSheetBytes+1))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if len(raw) > maxModelPricingSheetBytes {
		common.ApiErrorMsg(c, "File exceeds the 5 MB limit")
		return
	}

	ext := strings.ToLower(filepath.Ext(fh.Filename))
	var grid [][]string
	switch ext {
	case ".xlsx":
		grid, err = readXLSXGrid(raw)
	case ".csv":
		grid, err = readCSVGrid(raw)
	default:
		common.ApiErrorMsg(c, "Only .xlsx and .csv files are supported")
		return
	}
	if err != nil {
		common.ApiErrorMsg(c, fmt.Sprintf("Failed to read spreadsheet: %s", err.Error()))
		return
	}
	rows, errs, err := parseModelPricingGrid(grid)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, gin.H{
		"rows":   rows,
		"errors": errs,
	})
}

func readXLSXGrid(raw []byte) ([][]string, error) {
	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("workbook has no sheets")
	}
	return f.GetRows(sheets[0])
}

func readCSVGrid(raw []byte) ([][]string, error) {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	return r.ReadAll()
}

func normalizeSheetHeader(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer(" ", "_", "-", "_").Replace(s)
	return s
}

func parseModelPricingGrid(grid [][]string) ([]modelPricingSheetRow, []modelPricingSheetError, error) {
	if len(grid) == 0 {
		return nil, nil, fmt.Errorf("Spreadsheet is empty")
	}
	colMap := map[string]int{}
	for idx, cell := range grid[0] {
		switch normalizeSheetHeader(cell) {
		case "model_name", "model", "模型", "模型名称", "模型名稱":
			colMap["model_name"] = idx
		case "ratio", "discount", "wholesale_ratio", "retail_discount", "折扣", "批发折", "批發折", "零售折":
			colMap["ratio"] = idx
		case "daily_spend_usd", "daily_spend", "日限额", "日限額", "日限额(usd)", "日限額(usd)":
			colMap["daily_spend_usd"] = idx
		case "monthly_spend_usd", "monthly_spend", "月限额", "月限額", "月限额(usd)", "月限額(usd)":
			colMap["monthly_spend_usd"] = idx
		case "max_concurrency", "concurrency", "并发", "並發", "最大并发", "最大並發":
			colMap["max_concurrency"] = idx
		case "rpm":
			colMap["rpm"] = idx
		case "tpm":
			colMap["tpm"] = idx
		}
	}
	modelCol, ok := colMap["model_name"]
	if !ok {
		return nil, nil, fmt.Errorf("Missing required column: model_name")
	}
	cellAt := func(row []string, key string) string {
		idx, exists := colMap[key]
		if !exists || idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	rows := make([]modelPricingSheetRow, 0, max(len(grid)-1, 0))
	errs := make([]modelPricingSheetError, 0)
	for i := 1; i < len(grid); i++ {
		line := grid[i]
		allEmpty := true
		for _, cell := range line {
			if strings.TrimSpace(cell) != "" {
				allEmpty = false
				break
			}
		}
		if allEmpty {
			continue
		}
		modelName := ""
		if modelCol < len(line) {
			modelName = strings.TrimSpace(line[modelCol])
		}
		if modelName == "" {
			errs = append(errs, modelPricingSheetError{Row: i + 1, Message: "Missing model_name"})
			continue
		}
		rows = append(rows, modelPricingSheetRow{
			Row:             i + 1,
			ModelName:       modelName,
			Ratio:           cellAt(line, "ratio"),
			DailySpendUSD:   cellAt(line, "daily_spend_usd"),
			MonthlySpendUSD: cellAt(line, "monthly_spend_usd"),
			MaxConcurrency:  cellAt(line, "max_concurrency"),
			RPM:             cellAt(line, "rpm"),
			TPM:             cellAt(line, "tpm"),
		})
	}
	return rows, errs, nil
}
