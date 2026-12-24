import type { ReactNode } from "react";

import { BACKGROUND_POOL, MIYIN, backgroundLabel } from "../../api/art";
import {
  BACKGROUND_CUSTOM,
  BACKGROUND_MIYIN,
  BACKGROUND_RANDOM,
  type BackgroundPoolId,
} from "../../api/types";
import { useI18n } from "../../i18n";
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
  const { t } = useI18n();
  return (
    <div className={"bgpick__tile" + (active ? " bgpick__tile--on" : "")}>
      <Button
        variant="text"
        title={active ? t("settings.background.currentTitle", { label }) : label}
        onClick={onClick}
      >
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
 * 三排内容：**随机**（每次启动从背景池中选取一张）、**弥音渐变**（纯 CSS + 立绘）、
 * **背景池的 10 张图**（3 张弥音插画 / 3 张 HMCL 壁纸 / 4 张忘却的旋律）、
 * 以及**自定义…**（调用后端 `PickCustomBackground` 弹出文件选择框）。
 *
 * 底部是「换一张」：只在当前选的是「随机」时可用 —— 它只更换当次显示的那一张，
 * 不写配置（下次启动仍然随机）。
 */
export function BackgroundPicker() {
  const app = useAppState();
  const { t } = useI18n();
  const setting = app.settings.background;
  const custom = app.background.custom;

  function choose(id: BackgroundPoolId): void {
    void app.patchSettings({ background: id });
  }

  return (
    <div className="bgpick">
      <div className="bgpick__grid">
        {/* 随机：以四张池图拼合作为缩略图 */}
        <Tile
          label={t("settings.background.random")}
          active={setting === BACKGROUND_RANDOM}
          onClick={() => void app.patchSettings({ background: BACKGROUND_RANDOM })}
        >
          <span className="bgpick__mosaic" aria-hidden="true">
            {BACKGROUND_POOL.slice(0, 4).map((item) => (
              <span key={item.id} style={{ backgroundImage: "url(" + item.url + ")" }} />
            ))}
          </span>
        </Tile>

        {/* 弥音渐变：CSS 渐变 + 弥音立绘，不使用图片文件 */}
        <Tile
          label={t("settings.background.miyin")}
          active={setting === BACKGROUND_MIYIN}
          onClick={() => void app.patchSettings({ background: BACKGROUND_MIYIN })}
        >
          <span className="bgpick__gradient" aria-hidden="true">
            <img src={MIYIN.wink} alt="" />
          </span>
        </Tile>

        {/* 背景池中的固定图片 */}
        {BACKGROUND_POOL.map((item) => (
          <Tile
            key={item.id}
            label={backgroundLabel(item.id)}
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

        {/* 自定义：已选择时显示该图片，否则显示加号 */}
        <Tile
          label={t("settings.background.custom")}
          hint={custom ? t("settings.background.change") : t("settings.background.choose")}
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
          {t("settings.background.reroll")}
        </Button>
      </div>
    </div>
  );
}
