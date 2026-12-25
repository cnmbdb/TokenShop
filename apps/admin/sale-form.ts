// Keep the form's limits aligned with server/sales.go. The server always
// validates again; this check prevents an invalid rule from starting OAuth.
export type SaleMode = "inherit" | "auto" | "off";
export type SaleChoice = { Enabled: boolean; Models: string; Ratio: number };

export function buildSaleChoice(mode: SaleMode, rawModels: string, rawRatio: string): SaleChoice | undefined {
  if (mode === "inherit") return undefined;
  if (mode === "off") return { Enabled: false, Models: "", Ratio: 1 };
  const models = [...new Set(rawModels.split(",").map(model => model.trim()))];
  if (!models.length || models.length > 64 || models.some(model => !/^[a-zA-Z0-9][a-zA-Z0-9./:_+-]{0,127}$/.test(model))) {
    throw new Error("请填写有效托售模型（最多 64 个，以英文逗号分隔）");
  }
  const ratio = Number(rawRatio);
  if (!rawRatio.trim() || !Number.isFinite(ratio) || ratio < 0.01 || ratio > 100 || Math.abs(ratio * 10000 - Math.round(ratio * 10000)) > 1e-7) {
    throw new Error("请输入 0.01 至 100 的定价倍率，最多四位小数");
  }
  return { Enabled: true, Models: models.join(","), Ratio: ratio };
}
