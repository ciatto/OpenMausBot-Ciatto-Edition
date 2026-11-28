---
name: ciatto-evergreen-versions
description: Atualizar dependências, runtimes, Go, React/Vite, containers e PostgreSQL 19 da CIATTO somente depois de provar compatibilidade, vulnerabilidades, integridade e rollback.
---

# CIATTO — versões sempre atuais, depois de certificadas

**Quando usar:** revisão de versão, correções de CVE, atualização de bibliotecas, builds, deploys, upgrades Go/React/Vite/TypeScript, containers, Kubernetes e banco PostgreSQL. Esta skill é um procedimento, nunca uma permissão.

1. **Estado real:** descubra projeto, branch, outros agentes e PRs, runtime e lockfile efetivamente implantados, tags/digests, extensões e integrações. Não adivinhe números nem use versões salvas em conversas como fonte de verdade.
2. **Versões candidatas:** consulte a versão estável mais recente no fornecedor/registry e avisos oficiais. Para PostgreSQL CIATTO, a política atual autoriza **somente a linha 19.x**, na revisão minor *explicitamente testada*. Nunca adote 17/18 nem mude para a major 20 sem decisão versionada separada. Não confunda uma versão nova com automaticamente segura.
3. **Reprodutibilidade:** fixe versão exata e digest de container/lockfile; não use tags flutuantes `latest`, `19`, `main` como referência de produção. Verifique assinatura, checksums, procedência, licenças, dependências transitivas, SBOM e pacotes abandonados.
4. **Segurança obrigatória:** execute a auditoria oficial do ecossistema atualizada (Go: `govulncheck` + `go mod verify`; JavaScript: scanner do gerenciador de pacotes real; imagens: Trivy/Grype/controle CIATTO). Vulnerabilidade alta/crítica não mitigada ou scanner indisponível = **bloqueio**, não aprovação por ausência de resultados. Não desative verificações ou controles para liberar deploy.
5. **Compatibilidade:** trabalhe em branch isolada sem sobrescrever outro agente. Execute build, lint, tipagem, testes unitários/integração/race, contratos de API, migrações idempotentes, OAuth/RBAC/isolamento de tenants e E2E desktop/mobile onde aplicável. Testes de banco apenas em PostgreSQL19 e ambiente isolado. Prova de backup/restauração e réplica antes de mexer no banco produtivo.
6. **Reversão e produção:** antes de promover, preserve artefato anterior e confirme rollback executável. Canary pequeno, monitore saúde/erros e p50/p95/custo comparável, e expanda apenas se os gates reais passarem. Não interrompa automações ou serviços de outros agentes. Não crie mais infraestrutura se o caminho existente CIATTO Ops/Data resolve.
7. **Evidência:** registre SHA/digest, versão anterior e candidata, fontes e data, vulnerabilidades, comando/resultado dos testes, recibos de implantação, health real, impacto, rollback e lacunas. Nunca chame `production_verified` apenas por PR mergeado, HTTP 200 parcial ou testes locais.
8. **Falhas e delegação:** se um gate falhar, mantenha a versão segura atual; use a rota alternativa autorizada ou coordene com o proprietário do serviço, sem desabilitar segurança, forjar permissão, copiar tokens entre agentes ou repetir escritas externas ambíguas.

## Princípios de execução

- O CIATTO Ops MCP permanece a autoridade de ferramentas e grants; a skill não acrescenta autorização.
- Todo servidor/runtime precisa obter seu próprio consentimento e grant atual. Nunca salve OAuth, cookies ou credenciais no repositório, skill ou log.
- A versão Go usada para **compilar o binário real** deve ser confirmada por `go version -m /caminho/binario`, não apenas pelo `go version` no shell.
- Atualização do PostgreSQL 19 depende de orçamento de conexões, política de tenants, lease/HA/fencing, WAL/PITR, réplica e capacidade certificados pelo **CIATTO Data Global**; não migre bancos legados implicitamente.
- Só uma operação realmente verificada fica marcada como concluída. O trabalho de outros agentes e o cluster produtivo são preservados.
