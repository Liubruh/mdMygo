// Package version 保存编译期注入的应用版本与仓库元数据。
package version

import "strings"

// 以下变量由 GitHub Actions Release 流水线通过 -ldflags "-X ..." 在编译期注入；
// 本地直接 go build / go run 时保持默认开发标识。
var (
	Version   = "dev"
	Commit    = ""
	BuildTime = ""
	RepoOwner = "Liubruh"
	RepoName  = "mdMygo"
)

// Display 返回规范化后的当前版本展示字符串（如 "v0.1.0" 或 "dev"）。
func Display() string {
	v := strings.TrimSpace(Version)
	if v == "" {
		return "dev"
	}
	return v
}

// RepoSlug 返回 GitHub 仓库路径（owner/repo）。
func RepoSlug() string {
	owner := strings.TrimSpace(RepoOwner)
	repo := strings.TrimSpace(RepoName)
	if owner == "" {
		owner = "Liubruh"
	}
	if repo == "" {
		repo = "mdMygo"
	}
	return owner + "/" + repo
}

// ReleasesPageURL 返回 GitHub Releases 页面链接。
func ReleasesPageURL() string {
	return "https://github.com/" + RepoSlug() + "/releases"
}
