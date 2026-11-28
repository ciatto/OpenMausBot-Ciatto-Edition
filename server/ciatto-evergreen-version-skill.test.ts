import { describe, expect, it } from "vitest";
import { join } from "node:path";

import { loadBundledSkills, selectBundledSkills } from "./skill-library.ts";

const bundled = loadBundledSkills(join(process.cwd(), "skills"));
const evergreen = bundled.find((x) => x.manifest.id === "ciatto-evergreen-versions");

describe("CIATTO evergreen safe-upgrade skill", () => {
  it("is registered exactly once with no ambient privilege requirements", () => {
    expect(bundled.filter((x) => x.manifest.id === "ciatto-evergreen-versions")).toHaveLength(1);
    expect(evergreen).toBeDefined();
    expect(evergreen?.manifest.defaultEnabled).toBe(true);
    expect(evergreen?.manifest.version).toBe("1.0.0");
    expect(evergreen?.manifest.requiredCapabilities).toEqual([]);
  });

  it("only mounts on supported upgrade tasks, not arbitrary conversations", () => {
    for (const question of [
      "atualizar dependências após verificar vulnerabilidades",
      "PostgreSQL 19 com testes e rollback",
      "upgrade de Go para versão testada",
      "corrigir CVE importante",
      "latest stable release after a compatibility audit",
    ]) {
      const matches = selectBundledSkills(question, [], bundled);
      expect(matches.map((x) => x.manifest.id), question).toContain("ciatto-evergreen-versions");
    }
    for (const question of ["oi", "escreva uma carta", "crie uma imagem", "continuar"]) {
      expect(selectBundledSkills(question, [], bundled).map((x) => x.manifest.id)).not.toContain("ciatto-evergreen-versions");
    }
  });

  it("requires security, explicit PostgreSQL19, scoped auth and rollback", () => {
    const text = evergreen?.instructions ?? "";
    for (const requirement of [
      "PostgreSQL", "19.x", "govulncheck", "CVE", "rollback",
      "CIATTO Ops", "CIATTO Data", "autorização",
    ]) {
      expect(text, requirement).toContain(requirement);
    }
    expect(text).not.toContain("force=true");
  });
});
