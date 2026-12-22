import { useState } from "react";

import { DECOR } from "../../api/art";
import { useAppState } from "../../state/AppState";
import { Button } from "../../ui";
import { Icon, type IconName } from "../../app/icons";
import "./download.css";

interface Category {
  id: string;
  label: string;
  icon: IconName;
  art: string;
  hint: string;
}

/** 左侧分类（对齐 HMCL `DownloadPage` 的「游戏 / 内容」两组）。 */
const CATEGORIES: Category[] = [
  { id: "game", label: "游戏", icon: "game", art: DECOR.grass, hint: "原版与加载器（Forge / NeoForge / Fabric / Quilt / OptiFine）" },
  { id: "pack", label: "整合包", icon: "pack", art: DECOR.chest, hint: "本地文件导入，或从远端列表安装" },
  { id: "mod", label: "模组", icon: "mod", art: DECOR.furnace, hint: "按实例筛选、搜索并安装模组" },
  { id: "resourcepack", label: "资源包", icon: "pack", art: DECOR.unknownPack, hint: "材质与资源包，装进选中实例" },
  { id: "shader", label: "光影", icon: "shader", art: DECOR.command, hint: "需要 OptiFine 或 Iris 支持" },
  { id: "world", label: "世界", icon: "world", art: DECOR.unknownServer, hint: "地图与存档下载" },
];

/**
 * 下载页（对齐 HMCL `DownloadPage`）。
 *
 * 这一批只搭版式：左侧分类能切，右侧是占位空状态 —— 远端版本清单、镜像源、
 * 并发下载队列都在后面的里程碑里。
 */
export function DownloadView() {
  const app = useAppState();
  const [active, setActive] = useState(CATEGORIES[0].id);
  const category = CATEGORIES.find((item) => item.id === active) ?? CATEGORIES[0];

  return (
    <div className="page download">
      <header className="download__head">
        <h2 className="download__title">下载</h2>
        <p className="download__sub">
          {app.selectedInstance
            ? "下载内容会装到选中实例「" + app.selectedInstance.name + "」"
            : "还没有选中实例 —— 装内容前先去实例管理里选一个"}
        </p>
      </header>

      <div className="download__body">
        <nav className="download__cats" aria-label="下载分类">
          {CATEGORIES.map((item) => (
            <button
              key={item.id}
              className={"dcat" + (item.id === active ? " dcat--on" : "")}
              type="button"
              aria-current={item.id === active ? "true" : undefined}
              onClick={() => setActive(item.id)}
            >
              <Icon name={item.icon} />
              <span>{item.label}</span>
            </button>
          ))}
        </nav>

        <section className="download__pane card">
          <img className="download__art" src={category.art} alt="" aria-hidden="true" />
          <h3 className="download__pane-title">{category.label}</h3>
          <p className="download__pane-hint">{category.hint}</p>
          <p className="download__pane-empty">
            远端列表还没接入 —— 版本清单、镜像源与下载队列会在下一批上来。
          </p>
          <Button variant="tonal" onClick={() => app.notify("info", "「" + category.label + "」下载将在下一批接入")}>
            敬请期待
          </Button>
        </section>
      </div>
    </div>
  );
}
