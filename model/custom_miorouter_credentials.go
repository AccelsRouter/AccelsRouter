package model

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	mioAccountKeys = "MioRouterAccountAPIKeyChannelSecretMap"
	mioKeyNames    = "MioRouterAPIKeyNameChannelMap"
)

type MioCredentials struct {
	Key  string `json:"-"`
	Name string `json:"-"`
}

// Read both maps from one database snapshot. The options cache is refreshed
// one key at a time and cannot guarantee a consistent pair across replicas.
func mioCredentialMaps(tx *gorm.DB) (map[string]map[string]string, error) {
	var rows []Option
	if err := tx.Where(map[string]any{"key": []string{mioAccountKeys, mioKeyNames}}).Find(&rows).Error; err != nil {
		return nil, err
	}
	result := map[string]map[string]string{mioAccountKeys: {}, mioKeyNames: {}}
	for _, row := range rows {
		if strings.TrimSpace(row.Value) == "" {
			continue
		}
		var values map[string]string
		if common.UnmarshalJsonStr(row.Value, &values) != nil || values == nil {
			return nil, errors.New("invalid billing credentials")
		}
		result[row.Key] = values
	}
	return result, nil
}

func MioChannelCredentials(channel int) (MioCredentials, error) {
	maps, err := mioCredentialMaps(DB)
	if err != nil {
		return MioCredentials{}, err
	}
	id := strconv.Itoa(channel)
	return MioCredentials{strings.TrimSpace(maps[mioAccountKeys][id]), strings.TrimSpace(maps[mioKeyNames][id])}, nil
}

// A long-running comparison must not overwrite a concurrent rotation or deletion.
// Initialize and lock both rows in the same order even on first use.
func StoreMioCredentials(channel int, prior *MioCredentials, next MioCredentials) error {
	id := strconv.Itoa(channel)
	return DB.Transaction(func(tx *gorm.DB) error {
		options := []Option{{Key: mioAccountKeys, Value: "{}"}, {Key: mioKeyNames, Value: "{}"}}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&options).Error; err != nil {
			return err
		}
		maps, err := mioCredentialMaps(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if prior != nil && (strings.TrimSpace(maps[mioAccountKeys][id]) != prior.Key || strings.TrimSpace(maps[mioKeyNames][id]) != prior.Name) {
			return errors.New("credentials changed")
		}
		for _, opt := range options {
			values := maps[opt.Key]
			value := next.Key
			if opt.Key == mioKeyNames {
				value = next.Name
			}
			if value == "" {
				delete(values, id)
			} else {
				values[id] = value
			}
			raw, err := common.Marshal(values)
			if err != nil {
				return err
			}
			if err := tx.Model(&opt).Update("value", string(raw)).Error; err != nil {
				return err
			}
		}
		return bumpSyncTopic(tx, SyncTopicOptions)
	})
}
