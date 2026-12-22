import type { ReactNode } from "react";

import { BACKGROUND_POOL, MIYIN } from "../../api/art";
import {
  BACKGROUND_CUSTOM,
  BACKGROUND_MIYIN,
  BACKGROUND_RANDOM,
  type BackgroundPoolId,
} from "../../api/types";
import { useAppState } from "../../state/AppState";
import { Button } from "../../ui";

/**
 * 背景缩略图格子。
 *
 * 外层 `.bgpick__tile` 负责方块外形与选中态，里面的控件是控件层的 `Button`
 * （text 变体，铺满整格）—— 这样点击、键盘与自定义指针都跟着控件层走。
 */
function Tile({
  label,
  hint,
  active,
  onClick,
  children,
}: {
  label: string;
  hint?: string;
  active: boolean;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <div className={"bgpick__tile" + (active ? " bgpick__tile--on" : "")}>
      <Button variant="text" title={active ? label + "（当前）" : label} onClick={onClick}>
        <span className="bgpick__shot">{children}</span>
        <span className="bgpick__label">{label}</span>
        {hint && <span className="bgpick__hint">{hint}</span>}
      </Button>
    </div>
  );
}

/**
 * 设置页「外观 → 背景」的缩略图网格。
 *
 * 三排内容：**随机**（每次启动从背景池里挑一张）、**弥音渐变**（纯 CSS + 立绘）、
 * **背景池的 10 张图**（3 张弥音插画 / 3 张 HMCL 壁纸 / 4 张忘却的旋律）、
 * 以及**自定义…**（调后端 `PickCustomBackground` 弹文件选择框）。
 *
 * 底部是「换一张」：只在当前选的是「随机」时可用 —— 它只换当次显示的那一张，
 * 不写配置（下次启动照旧随机）。
 */
export function BackgroundPicker() {
  const app = useAppState();
  const setting = app.settings.background;
  const custom = app.background.custom;

  function choose(id: BackgroundPoolId): void {
    void app.patchSettings({ background: id });
  }

  return (
    <div className="bgpick">
      <div className="bgpick__grid">
        {/* 随机：用四张池图拼个九宫格当缩略图 */}
        <Tile
          label="随机"
          active={setting === BACKGROUND_RANDOM}
          onClick={() => void app.patchSettings({ background: BACKGROUND_RANDOM })}
        >
          <span className="bgpick__mosaic" aria-hidden="true">
            {BACKGROUND_POOL.slice(0, 4).map((item) => (
              <span key={item.id} style={{ backgroundImage: "url(" + item.url + ")" }} />
            ))}
          </span>
        </Tile>

        {/* 弥音渐变：不用图片文件，CSS 渐变 + 弥音立绘 */}
        <Tile
          label="弥音渐变"
          active={setting === BACKGROUND_MIYIN}
          onClick={() => void app.patchSettings({ background: BACKGROUND_MIYIN })}
        >
          <span className="bgpick__gradient" aria-hidden="true">
            <img src={MIYIN.wink} alt="" />
          </span>
        </Tile>

        {/* 背景池：10 张图 / 3 张弥音插画 / 3 张 HMCL 壁纸 / 4 张忘却的旋律 */}
        {BACKGROUND_POOL.map((item) => (
          <Tile
            key={item.id}
            label={item.label}
            active={setting === item.id}
            onClick={() => choose(item.id)}
          >
            <span
              className="bgpick__image"
              style={{ backgroundImage: "url(" + item.url + ")" }}
              aria-hidden="true"
            />
          </Tile>
        ))}

        {/* 自定义：选过就显示那张图，否则显示加号 */}
        <Tile
          label="自定义…"
          hint={custom ? "更换图片" : "选择图片"}
          active={setting === BACKGROUND_CUSTOM}
          onClick={() => void app.pickCustomBackground()}
        >
          {custom ? (
            <span
              className="bgpick__image"
              style={{ backgroundImage: "url(" + custom + ")" }}
              aria-hidden="true"
            />
          ) : (
            <span className="bgpick__plus" aria-hidden="true">
              +
            </span>
          )}
        </Tile>
      </div>

      <div className="bgpick__foot">
        <Button
          variant="outline"
          disabled={setting !== BACKGROUND_RANDOM}
          onClick={() => app.rerollBackground()}
        >
          换一张
        </Button>
      </div>
    </div>
  );
}
