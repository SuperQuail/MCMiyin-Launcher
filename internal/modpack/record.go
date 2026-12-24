package modpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// recordsFileName 是整合包导入记录的文件名（位于启动器数据目录 <dataDir> 下）。
const recordsFileName = "modpack_installs.json"

// Record 是一条整合包导入记录：记录实例对应的整合包来源与受管文件。
//
// 记录存在 <dataDir>/modpack_installs.json，按实例 id 索引；更新整合包时据此找到
// 整合包文件、核对文件是否齐全，并清理清单里已不再列出的旧文件。
type Record struct {
	// InstanceID 实例 id。
	InstanceID string `json:"instance_id"`
	// Format 整合包格式："mrpack" | "curseforge" | "multimc"。
	Format string `json:"format"`
	// SourcePath 导入时使用的整合包文件路径。
	SourcePath string `json:"source_path"`
	// Name 整合包名称。
	Name string `json:"name"`
	// Version 整合包版本。
	Version string `json:"version"`
	// UpdatedAt 最近一次导入或更新的时间（RFC3339，UTC）。
	UpdatedAt string `json:"updated_at"`
	// ManagedFiles 由整合包管理的文件（相对实例内容目录的路径）。
	ManagedFiles []string `json:"managed_files"`
}

// recordsMu 串行化对记录文件的「读盘 → 改内存 → 原子写盘」。
var recordsMu sync.Mutex

// recordsPath 返回记录文件路径。
func recordsPath(dataDir string) string {
	return filepath.Join(dataDir, recordsFileName)
}

// Records 读取全部整合包导入记录（实例 id → 记录）；文件不存在时返回空表。
func Records(dataDir string) (map[string]Record, error) {
	recordsMu.Lock()
	defer recordsMu.Unlock()
	return loadRecordsLocked(dataDir)
}

// loadRecordsLocked 读取记录文件（调用方持锁）。
func loadRecordsLocked(dataDir string) (map[string]Record, error) {
	data, err := os.ReadFile(recordsPath(dataDir))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]Record{}, nil
		}
		return nil, fmt.Errorf("读取整合包记录失败：%w", err)
	}
	records := map[string]Record{}
	if strings.TrimSpace(string(data)) == "" {
		return records, nil
	}
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, fmt.Errorf("解析整合包记录失败：%w", err)
	}
	if records == nil {
		records = map[string]Record{}
	}
	return records, nil
}

// FindRecord 返回某个实例的整合包记录；没有记录时第二个返回值为 false。
func FindRecord(dataDir, instanceID string) (Record, bool, error) {
	if strings.TrimSpace(dataDir) == "" {
		return Record{}, false, errors.New("启动器数据目录不可用")
	}
	records, err := Records(dataDir)
	if err != nil {
		return Record{}, false, err
	}
	record, ok := records[strings.TrimSpace(instanceID)]
	return record, ok, nil
}

// SaveRecord 写入一条整合包记录（覆盖同实例的旧记录）。
func SaveRecord(dataDir string, record Record) error {
	if strings.TrimSpace(dataDir) == "" {
		return errors.New("启动器数据目录不可用")
	}
	id := strings.TrimSpace(record.InstanceID)
	if id == "" {
		return errors.New("整合包记录缺少实例 id")
	}
	record.InstanceID = id

	recordsMu.Lock()
	defer recordsMu.Unlock()
	records, err := loadRecordsLocked(dataDir)
	if err != nil {
		return err
	}
	records[id] = record
	return saveRecordsLocked(dataDir, records)
}

// DeleteRecord 删除某个实例的整合包记录；没有记录时也返回 nil。
func DeleteRecord(dataDir, instanceID string) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	id := strings.TrimSpace(instanceID)
	if id == "" {
		return nil
	}
	recordsMu.Lock()
	defer recordsMu.Unlock()
	records, err := loadRecordsLocked(dataDir)
	if err != nil {
		return err
	}
	if _, ok := records[id]; !ok {
		return nil
	}
	delete(records, id)
	return saveRecordsLocked(dataDir, records)
}

// RenameRecord 在实例改名后把整合包记录迁移到新 id；实例没有记录时返回 nil。
func RenameRecord(dataDir, oldID, newID string) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	oldID, newID = strings.TrimSpace(oldID), strings.TrimSpace(newID)
	if oldID == "" || newID == "" || oldID == newID {
		return nil
	}
	recordsMu.Lock()
	defer recordsMu.Unlock()
	records, err := loadRecordsLocked(dataDir)
	if err != nil {
		return err
	}
	record, ok := records[oldID]
	if !ok {
		return nil
	}
	delete(records, oldID)
	record.InstanceID = newID
	records[newID] = record
	return saveRecordsLocked(dataDir, records)
}

// saveRecordsLocked 原子写入记录文件（调用方持锁）。
func saveRecordsLocked(dataDir string, records map[string]Record) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("创建数据目录失败：%w", err)
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化整合包记录失败：%w", err)
	}
	data = append(data, '\n')
	return writeFileAtomic(recordsPath(dataDir), data)
}

// writeFileAtomic 用「同目录临时文件 + rename」写文件，避免留下半个文件。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("创建临时文件失败：%w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		tmp.Close()
		os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("写入临时文件失败：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("刷盘失败：%w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("关闭临时文件失败：%w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("替换文件 %q 失败：%w", path, err)
	}
	return nil
}
