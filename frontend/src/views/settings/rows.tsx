import type { ReactNode } from "react";

/** 一行设置项：左边标题 + 副标题，右边控件（对齐 HMCL `SettingItem`）。 */
export function SettingRow({
  title,
  sub,
  children,
}: {
  title: string;
  sub?: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="set-item">
      <div className="set-item__text">
        <span className="set-item__title">{title}</span>
        {sub && <span className="set-item__sub">{sub}</span>}
      </div>
      <div className="set-item__ctl">{children}</div>
    </div>
  );
}

/** 一组设置的容器：小标题 + 玻璃列表框。 */
export function SettingGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="set-group">
      <h3 className="set-group__title">{title}</h3>
      {children}
    </section>
  );
}
