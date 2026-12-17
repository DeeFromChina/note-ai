package store

import (
	"os"
	"path/filepath"
	"strings"

	"noteai/internal/dataformat"
)

// legacyLocalDir 是旧版 SingleUser 模式下 owner 的磁盘目录名。
// 旧版 currentUser 在单用户模式下固定返回 "local"，数据都落在 sessions/local、topics/local。
// 新版 owner 改为 DeepSeek 账号 identity（或 fingerprint、空串落 _local），
// 因此升级后需把该目录下的数据 re-own 到新 owner。
const legacyLocalDir = "local"

// MigrateLegacyOwner 把旧版单用户目录（sessions/local、topics/local）下的数据
// 迁移到新 owner 目录，并同步更新会话 meta.json 的 owner 字段。
//
// 幂等性：local 目录不存在或已空时直接返回；目标已存在同名项时跳过不覆盖。
// owner 为空串时目标目录为 _local（LegacyOwnerDir），meta owner 记空串。
func MigrateLegacyOwner(dataDir, owner string) error {
	owner = strings.TrimSpace(owner)
	target := ownerDirName(owner)
	if target == legacyLocalDir {
		return nil
	}
	return migrateOwnerDir(dataDir, legacyLocalDir, target, owner)
}

// MigrateOwnerAlias 把 fromOwner 目录下的会话与主题归并到 toOwner 目录，
// 用于账号身份标识从 fingerprint 升级为 identity 时的数据归属迁移。
// 幂等性：源目录不存在或已空时直接返回；目标已存在同名项时跳过不覆盖。
func MigrateOwnerAlias(dataDir, fromOwner, toOwner string) error {
	fromOwner = strings.TrimSpace(fromOwner)
	toOwner = strings.TrimSpace(toOwner)
	if fromOwner == "" || toOwner == "" || fromOwner == toOwner {
		return nil
	}
	return migrateOwnerDir(dataDir, ownerDirName(fromOwner), ownerDirName(toOwner), toOwner)
}

// migrateOwnerDir 把 fromDir 目录下的会话与主题归并到 toDir 目录，
// 会话 meta.json 的 owner 字段更新为 newOwner。
func migrateOwnerDir(dataDir, fromDir, toDir, newOwner string) error {
	if fromDir == toDir {
		return nil
	}
	if err := migrateOwnerSessions(dataDir, fromDir, toDir, newOwner); err != nil {
		return err
	}
	return migrateOwnerTopics(dataDir, fromDir, toDir)
}

func migrateOwnerSessions(dataDir, fromDir, toDir, newOwner string) error {
	base := dataformat.SessionsDir(dataDir)
	src := filepath.Join(base, fromDir)
	dst := filepath.Join(base, toDir)

	entries, err := os.ReadDir(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		srcDir := filepath.Join(src, id)
		dstDir := filepath.Join(dst, id)
		if _, statErr := os.Stat(dstDir); statErr == nil {
			// 目标已存在同名会话，跳过不覆盖，避免覆盖新数据。
			continue
		}
		// 先改 meta.json 的 owner，再移动目录：即使移动失败，数据仍留在源目录，
		// 下次启动会重试，不会丢数据。
		if err := reownSessionMeta(srcDir, newOwner); err != nil {
			// meta 损坏的会话跳过，保留原数据待人工处理。
			continue
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		if err := os.Rename(srcDir, dstDir); err != nil {
			return err
		}
	}
	// 清理空的源目录；残留空目录无害，忽略错误。
	_ = os.Remove(src)
	return nil
}

func reownSessionMeta(dir, owner string) error {
	meta, err := readMeta(dir)
	if err != nil {
		return err
	}
	meta.Owner = owner
	return writeMeta(dir, meta)
}

func migrateOwnerTopics(dataDir, fromDir, toDir string) error {
	base := dataformat.TopicsDir(dataDir)
	src := filepath.Join(base, fromDir)
	dst := filepath.Join(base, toDir)

	entries, err := os.ReadDir(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		srcFile := filepath.Join(src, name)
		dstFile := filepath.Join(dst, name)
		if _, statErr := os.Stat(dstFile); statErr == nil {
			continue
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return err
		}
		if err := os.Rename(srcFile, dstFile); err != nil {
			return err
		}
	}
	_ = os.Remove(src)
	return nil
}