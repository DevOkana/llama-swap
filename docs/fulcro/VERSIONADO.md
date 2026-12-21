# Política de versionado de Fulcro

Fulcro se versiona de forma independiente de llama-swap con [SemVer 2.0.0](https://semver.org/lang/es/),
siguiendo la skill `semver-guardian` (repositorio DevOkana/Fulcro-semver).

- **Componente:** el binario `llama-swap` de este fork (servidor, UI embebida y gestor de modelos).
- **Contrato público:** formato de `config.yaml` (incluido `routing.router.settings.capacity.placement`),
  API HTTP (`/v1/*`, `/api/placement`, gestor de modelos), cabeceras `X-Llama-Swap-*` y flags de la CLI.
- **Base de upstream:** llama-swap v284. Las versiones `vNNN` de upstream no son versiones de Fulcro; los
  cambios de upstream se traen de forma explícita y se clasifican por su efecto.
- **Fuente de verdad:** la tag Git anotada `vX.Y.Z[-canal.N]`; el binario la recibe por `-X main.version`
  (goreleaser). Las notas de cada versión van en `changelog/vX.Y.Z[-canal.N].md`.
- **Canales:** `alpha.N` → `beta.N` → `rc.N` → estable (N empieza en 1). Los prelanzamientos se publican
  como *pre-release* en GitHub.
- **Política 0.x:** funcionalidad nueva o cambios incompatibles suben el minor; correcciones compatibles, el
  patch. `1.0.0` solo con decisión explícita de estabilizar el contrato.
- **Inmutabilidad:** una versión publicada no se retaguea, no se borra ni se reutiliza con otro contenido.
- **Requisitos para publicar:** CI de Linux en verde (`go test`, `go vet`, pruebas de UI), notas de versión
  revisadas y, para una versión estable, validación en producción del reparto entre GPUs.

## Cómo publicar

```sh
# 1. Notas de la versión (primera línea = título; el workflow la quita)
$EDITOR changelog/v0.1.0-rc.1.md && git commit -am "release: notes for v0.1.0-rc.1"
# 2. Tag anotada (comprueba formato, que no exista y que haya notas)
make release VERSION=0.1.0-rc.1
# 3. Publicar: el workflow goreleaser compila y crea la release en GitHub
git push origin main v0.1.0-rc.1
```

## Historial

| Versión | Fecha | Estado |
|---|---|---|
| v0.1.0-rc.1 | 2026-12-21 | Candidata: alcance cerrado; falta validar el reparto en producción |
