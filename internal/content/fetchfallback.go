package content

import (
	"context"
	"errors"
	"os"
)

// fetchWithFallback 用候选地址依次下载一个内容文件。
//
// 对齐 HMCL 的候选源逐个尝试：开启镜像时先试镜像地址，失败删掉可能写了一半的目标
// 文件再回退官方地址（不同源的字节不一定一致，半成品不能续传）。两个候选都失败时
// 返回两者的根因（便于界面提示）。
func (c *Client) fetchWithFallback(ctx context.Context, file VersionFile, dest string) error {
	if c.Fetcher == nil {
		return errors.New("下载器尚未就绪")
	}
	candidates := c.candidateURLs(file.URL)
	var firstErr error
	for i, endpoint := range candidates {
		err := c.Fetcher.Fetch(ctx, endpoint, dest, file.SHA1, nil)
		if err == nil {
			return nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if firstErr == nil {
			firstErr = err
		}
		if i == len(candidates)-1 {
			return err
		}
		// 换源前清掉半成品，避免下一次下载把它当作可续传的临时文件。
		_ = os.Remove(dest)
		_ = os.Remove(dest + ".part")
	}
	return firstErr
}
