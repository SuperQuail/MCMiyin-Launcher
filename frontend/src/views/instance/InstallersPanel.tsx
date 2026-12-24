import { useState } from "react";

import { DECOR, loaderIcon, loaderLabel } from "../../api/art";
import type { InstalledLoader } from "../../api/types";
import { useI18n } from "../../i18n";
import { useAppState } from "../../state/AppState";
import { Button, Sheet } from "../../ui";

/**
 * 实例的「自动安装」页签（对齐 HMCL `GameSettingsPage` 的安装器列表）：
 * 列出实例上已安装的加载器与版本，可逐个删除（二次确认）。
 */
export function InstallersPanel({
  instanceId,
  loaders,
  onChanged,
}: {
  instanceId: string;
  loaders: InstalledLoader[];
  /** 删除成功后通知上层刷新实例详情。 */
  onChanged: () => void;
}) {
  const app = useAppState();
  const { t } = useI18n();
  const [pending, setPending] = useState<InstalledLoader | null>(null);
  const [removing, setRemoving] = useState(false);

  async function confirmRemove(): Promise<void> {
    if (!pending || removing) return;
    setRemoving(true);
    await app.removeLoader(instanceId);
    setRemoving(false);
    setPending(null);
    onChanged();
  }

  return (
    <section className="panel card inst-installers">
      <header className="inst-installers__head">
        <h4 className="panel__title">{t("instance.tab.installers")}</h4>
      </header>

      {loaders.length === 0 ? (
        <div className="inst-content__empty">
          <p className="inst-content__empty-title">{t("instance.installers.empty")}</p>
        </div>
      ) : (
        <ul className="inst-installers__list">
          {loaders.map((item) => (
            <li key={item.kind} className="inst-installers__row">
              <span className="inst-installers__icon">
                <img
                  src={loaderIcon(item.kind) ?? DECOR.craftTable}
                  alt=""
                  aria-hidden="true"
                />
              </span>
              <span className="inst-installers__text">
                <span className="inst-installers__name">{loaderLabel(item.kind)}</span>
                {item.version && <span className="inst-installers__sub">{item.version}</span>}
              </span>
              <Button variant="text" onClick={() => setPending(item)}>
                {t("common.delete")}
              </Button>
            </li>
          ))}
        </ul>
      )}

      {pending && (
        <Sheet
          title={t("instance.installers.removeTitle")}
          onClose={() => setPending(null)}
          actions={
            <>
              <Button onClick={() => setPending(null)}>{t("common.cancel")}</Button>
              <Button variant="danger" loading={removing} onClick={() => void confirmRemove()}>
                {t("common.delete")}
              </Button>
            </>
          }
        >
          <p className="sheet__note">
            {t("instance.installers.removeConfirm", { name: loaderLabel(pending.kind) })}
          </p>
        </Sheet>
      )}
    </section>
  );
}
