export const isAgy = new URLSearchParams(location.search).get("provider") === "agy";
export const backendName = isAgy ? "agy" : "Codex";
export const backendID = isAgy ? "agy" : "codex";
