---
type: feat
scope: instance
packages:
  go@github.com/SuperQuail/MCMiyin-Launcher: minor
  npm@minecraft-miyin-launcher-ui: minor
---

实例设置新增「自动分配内存」（对齐 HMCL 按设备物理内存计算堆上限，无法计算时回退设置值，用户已指定 `-Xmx` 时以用户为准），并提供设备内存总量 / 可用量 / 建议值的读取接口供设置界面展示滑块；设置里的游戏目录在默认目录时展示为 `.minecraft`，便于识别「跟随启动器」与自定义目录。
