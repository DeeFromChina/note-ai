package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"noteai/internal/dataformat"
	"noteai/internal/migrate"
)

func main() {
	dataFlag := flag.String("data", "data", "数据目录，需与 note-ai 使用的一致")
	dryRun := flag.Bool("dry-run", false, "只做转换与校验，不改动真实数据目录")
	purge := flag.Bool("purge", false, "确认迁移无误后，删除归档目录 sessions/_legacy")
	batchSize := flag.Int("batch", 200, "每批写入的消息条数，控制内存占用")
	flag.Parse()

	abs, err := filepath.Abs(*dataFlag)
	if err != nil {
		exitf("解析数据目录失败: %v", err)
	}

	fmt.Printf("%s %s\n", dataformat.LegacyToolName, dataformat.LegacyToolVersion)
	fmt.Printf("数据目录: %s\n", abs)

	if *purge {
		deleted, err := migrate.Purge(abs)
		if err != nil {
			exitf("%v", err)
		}
		if deleted {
			fmt.Printf("已删除归档目录 %s 与 %s。\n",
				filepath.Join(abs, "sessions", dataformat.ArchiveDirName),
				filepath.Join(abs, "topics", dataformat.ArchiveDirName))
		} else {
			fmt.Println("没有可删除的归档目录，无需处理。")
		}
		return
	}

	if *batchSize <= 0 {
		exitf("batch 必须大于 0")
	}

	if marker, ok := dataformat.Read(abs); ok && marker.Schema >= dataformat.CurrentSchema {
		fmt.Printf("当前数据已经是 schema %d，无需迁移。\n", marker.Schema)
		return
	}

	opts := migrate.Options{BatchSize: *batchSize}
	if *dryRun {
		result, err := migrate.DryRun(abs, opts)
		if err != nil {
			printResult(result, true)
			exitf("%v", err)
		}
		printResult(result, true)
		fmt.Printf("dry-run 完成：%d 个会话、%d 个主题文档全部转换并校验通过，真实数据未做任何改动。\n",
			result.SessionsMigrated, result.TopicsMigrated)
		return
	}

	result, err := migrate.Run(abs, opts)
	if err != nil {
		printResult(result, false)
		exitf("%v", err)
	}
	printResult(result, false)
	fmt.Printf("迁移完成：%d 个会话、%d 个主题文档已转换为 schema %d。\n",
		result.SessionsMigrated, result.TopicsMigrated, dataformat.CurrentSchema)
	fmt.Printf("原始文件已归档到 %s 与 %s，确认无误后可执行 %s -purge 删除。\n",
		filepath.Join(abs, "sessions", dataformat.ArchiveDirName),
		filepath.Join(abs, "topics", dataformat.ArchiveDirName),
		dataformat.LegacyToolName)
}

func printResult(result *migrate.Result, dryRun bool) {
	if result == nil {
		return
	}
	for _, file := range result.Files {
		fmt.Printf("  [通过] %s -> %s（%d 条消息）\n", file.File, file.SessionID, file.Messages)
	}
	for _, item := range result.SessionFailures {
		fmt.Printf("  [失败] %s\n", item)
	}
	if len(result.SessionFailures) > 0 {
		fmt.Printf("\n有 %d 个文件未通过转换或校验，原始文件保持不动。\n", len(result.SessionFailures))
	}
	if len(result.TopicFailures) > 0 {
		fmt.Printf("有 %d 个主题文档未通过转换或校验，原始文件保持不动。\n", len(result.TopicFailures))
		for _, item := range result.TopicFailures {
			fmt.Printf("  - %s\n", item)
		}
	}
}

func exitf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}