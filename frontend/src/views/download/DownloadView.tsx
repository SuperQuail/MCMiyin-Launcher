import { useState } from "react";

import { DECOR } from "../../api/art";
import { useAppState } from "../../state/AppState";
import { Choice } from "../../ui";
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
  { id: "game", label: "游戏", icon: "game", art: DECOR.grass, hint: "原版与加载器" },
  { id: "pack", label: "整合包", icon: "pack", art: DECOR.chest, hint: "整合包文件" },
  { id: "mod", label: "模组", icon: "mod", art: DECOR.furnace, hint: "模组文件" },
  { id: "resourcepack", label: "资源包", icon: "pack", art: DECOR.unknownPack, hint: "资源包文件" },
  { id: "shader", label: "光影", icon: "shader", art: DECOR.command, hint: "光影包文件" },
  { id: "world", label: "世界", icon: "world", art: DECOR.unknownServer, hint: "地图存档" },
];

/**
 * 下载页（对齐 HMCL `DownloadPage`）：**左侧分类 tab + 右侧列表**。
 *
 * 左侧 tab 用控件层的 `Choice`（原生 radio）横竖重排成导航栏，右侧是列表骨架 ——
 * 远端版本清单、镜像源与下载队列都在后面的里程碑里，所以列表现在是空状态。
 */
export function DownloadView() {
  const app = useAppState();
  const [active, setActive] = useState(CATEGORIES[0].id);
  const category = CATEGORIES.find((item) => item.id === active) ?? CATEGORIES[0];

  return (
    <div className="page download">
      <header className="page-head">
        <div>
          <h2 className="page-head__title">下载</h2>
          <p className="page-head__sub">
            {app.selectedInstance ? "目标实例：" + app.selectedInstance.name : "未选择实例"}
          </p>
        </div>
      </header>

      <div className="download__body">
        {/* 左侧分类 tab（横排的 Choice 竖过来摆，带图标） */}
        <div className="dtabs">
          <Choice
            name="download-category"
            value={active}
            options={CATEGORIES.map((item) => ({
              value: item.id,
              label: (
                <span className="dtabs__label">
                  <Icon name={item.icon} />
                  {item.label}
                </span>
              ),
            }))}
            onChange={setActive}
          />
        </div>

        {/* 右侧列表 */}
        <section className="dl-list card">
          <header className="dl-list__head">
            <h3 className="dl-list__title">{category.label}</h3>
            <span className="dl-list__hint">{category.hint}</span>
          </header>

          <div className="dl-list__columns">
            <span>名称</span>
            <span>版本</span>
            <span>说明</span>
          </div>

          <div className="dl-list__empty">
            <img className="dl-list__art" src={category.art} alt="" aria-hidden="true" />
            <p className="dl-list__empty-title">暂无内容</p>
            <p className="dl-list__empty-text">远端下载源尚未接入。</p>
          </div>
        </section>
      </div>
    </div>
  );
}
