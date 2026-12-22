// Package download 实现启动器内置的多线程分片下载器与自定义链接下载任务管理器。
//
// 这里只用标准库自己实现传输层，不引入第三方下载库：
//
//   - 多线程分片：先探测资源大小与 Accept-Ranges，支持 Range 时按 ChunkSize
//     切片，由 Threads 个 worker 并发 Range 请求，用 WriteAt 写到
//     <dest>.part 的对应偏移；服务器不支持 Range 或大小未知时回退单线程。
//   - 断点续传：<dest>.part.json 记录 url/total/sha1/分片进度，中断后再下载会
//     跳过已完成分片、只请求缺失区间。
//   - 校验与安装：全部下完后校验 sha1，通过才 rename 成 dest 并清理 sidecar，
//     所以中途失败不会留下「看起来下完了」的错误文件。
//   - 任务管理：Manager 维护自定义链接任务（暂停/恢复/重新下载/取消/移除），
//     任务列表原子持久化到 <dataDir>/downloads.json，状态变化与进度经 Events
//     回调推给前端。
//
// 安装系统（internal/install）只通过 Fetcher 接口使用 Manager.Fetch，因此本包
// 不依赖任何上层包，也只额外依赖 internal/version（拼 User-Agent）。
package download
