# ADR — autorización del contexto por petición

**Estado: implementado.**

## Decisión

El router de placement admite `X-Llama-Swap-Context-Tokens` para una petición
local. Un valor no vacío requiere una credencial real y un permiso
`allowHeaderFlag` que coincida con `context-tokens`. El permiso `gpu` es
independiente. Una concesión comodín como `allowHeaderFlag: '*'` también
coincide: las claves con `FullAccess` la reciben. El acceso anónimo sin
credencial no autoriza el cambio aunque tenga concesiones amplias.

El modelo debe configurar `placement.maxContextTokens` positivo. El valor de
la cabecera debe ser un entero decimal positivo que no supere ese máximo. Una
única cabecera vacía no solicita cambio; los valores malformados o duplicados
se rechazan. En placement, una cabecera retirada por falta de permiso produce 403; una
petición sin credencial con override habilitado también produce 403. Si el
override está deshabilitado o el valor es malformado, puede responder 400. La cabecera se elimina antes
de enviar la petición al proceso o a un peer.

El planificador comprueba la capacidad y la compatibilidad de la instancia.
Si hace falta cambiar un proceso residente, las peticiones activas se drenan
antes de detenerlo y cargar la nueva configuración. Una petición posterior sin
la cabecera usa el contexto configurado del modelo.

## Referencias

- `internal/router/placement.go` y `internal/router/authgrants.go`:
  parsing y autorización de las cabeceras.
- `internal/auth/headerflag.go` y `internal/auth/grant/fullaccess.go`:
  concesiones y tratamiento de cabeceras no autorizadas.
- `internal/router/scheduler/context_transition.go`: planificación y cambio de
  contexto.
- [placement-api](placement-api.md): formato de cabeceras y códigos HTTP.
