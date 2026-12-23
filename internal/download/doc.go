// Package download 实现启动器内置的多线程分片下载器与自定义链接下载任务管理器。
//
// 传输层只使用标准库实现，不引入第三方下载库。整体流程对齐 HMCL 的
// FetchTask / FileDownloadTask（单连接流式下载是默认路径，重试间隔 200ms，
// 连接与读取超时 10s，4xx 不重试），多线程分片为本实现的扩展：
//
//   - 首请求不带 Range：小文件（< 2×ChunkSize）与不支持 Range / 长度未知的资源
//     直接把这份 200 响应流式写进 <dest>.part，一个请求就下完（绝大多数资源对象
//     都是这种）；只有「启用多线程 + 大小 >= 2×ChunkSize + 服务器声明
//     Accept-Ranges: bytes」的大文件（客户端 jar 等）才按 ChunkSize 切片，由
//     Threads 个 worker 并发 Range 请求、用 WriteAt 写到 .part 的对应偏移。
//   - 断点续传：<dest>.part.json 记录 url/total/sha1/分片进度，中断后再下载会
//     跳过已完成分片、只请求缺失区间。
//   - 校验与安装：全部下完后校验长度与 sha1，通过才 rename 成 dest 并清理 sidecar，
//     因此中途失败不会留下「看起来已下载完成」的错误文件；dest 已存在且 sha1 匹配时
//     直接成功，不发起任何请求（安装时可省掉成千上万个已下载资源文件的重复下载）。
//   - 任务管理：Manager 维护自定义链接任务（暂停/恢复/重新下载/取消/移除），
//     任务列表原子持久化到 <dataDir>/downloads.json，状态变化与进度经 Events
//     回调推给前端。
//
// 安装系统（internal/install）只通过 Fetcher 接口使用 Manager.Fetch，因此本包
// 不依赖任何上层包，也只额外依赖 internal/version（拼 User-Agent）。
package download
