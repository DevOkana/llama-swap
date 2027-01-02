# Guía de Fulcro: reparto de modelos entre GPU

Fulcro añade colocación por capacidad al router de llama-swap. Esta guía describe
la configuración y el comportamiento del código actual. Hay más detalles en
[capacity-placement](../kb/guides/operations/capacity-placement.md),
[placement-api](../development/placement-api.md) y
[model-manager](../kb/guides/operations/model-manager.md).

## 1. Idea general

Con `routing.router.use: capacity` y `capacity.placement`, cada modelo local
declara su memoria en `placement.singleMiB`, `splitMiB` o ambos. El planificador
compara esas necesidades con los presupuestos de GPU, reutiliza instancias
compatibles y decide si debe cargar, esperar o desalojar modelos inactivos. Este
modo es distinto de los pools declarados mediante `capacities`: no mezcles ambas
formas de contabilidad en la misma configuración de placement.

## 2. Qué pasa con una petición

Una instancia compatible y lista con ranuras disponibles puede atender una
petición sin requerir VRAM adicional; una GPU caída o con un fallo grave puede
impedir su uso. Para una carga nueva se consideran el presupuesto, el margen,
la presión externa, las instancias y las reservas pendientes. Las víctimas
deben estar inactivas y no estar protegidas. La política `lru` favorece las
menos recientes; `demand` usa la demanda observada. Si no hay un plan disponible,
la petición puede esperar hasta `queueTimeoutSeconds`.

Con `serialLoads: true`, en placement una carga mayor de 2 GiB espera si ya hay
otra carga activa; una carga de hasta 2 GiB puede continuar. Los desalojos de
placement usan la parada asíncrona cuando el router proporciona ese mecanismo.

## 3. Capacidad y salud de GPU

El reparto automático admite GPU NVIDIA, probado con dos Tesla P40, y en fase
beta GPU AMD en Linux mediante Vulkan. Las AMD se nombran por su dirección PCI
(`PCI-0000:03:00.0`), cada modelo usa una sola y no se mezclan con NVIDIA. Hace
falta un `llama-server` compilado con Vulkan y la capa de selección de Mesa. Una
GPU integrada se presupuesta por la memoria que le reserva el firmware.

Sin driver no carga ningún modelo: con capacidad automática la configuración se
rechaza, y con `capacityMiB` fijo las peticiones esperan y terminan en un 503
`queue_timeout`. Para Intel o ROCm usa los grupos, o `capacity` con `pools` y
sin `placement`, y elige el dispositivo en el comando de cada modelo.

Se pueden enumerar UUID o dejar que el arranque detecte las GPU. Si se
omite `capacityMiB`, el presupuesto se obtiene del driver como memoria total
menos memoria reservada; un valor explícito permanece como presupuesto fijado.
`marginMiB` y `externalMiB` expresan reservas adicionales en MiB.

El sondeo del driver obtiene memoria usada y procesos mediante `nvidia-smi`, o
los ficheros del driver `amdgpu`.
La lectura de cada GPU se hace concurrentemente y comparte un plazo acotado;
una muestra fallida o antigua puede impedir nuevas cargas en la GPU afectada. Antes
de la primera muestra no se informa que el UUID falte. El monitor de inventario
marca dispositivos sospechosos o fuera de línea y exige muestras correctas para
recuperarlos.

En contenedores, los PID del driver y del proceso pueden pertenecer a espacios
de nombres distintos. La atribución usa también la memoria esperada de las
instancias propias en cada GPU; no identifica inequívocamente los procesos de
otros contenedores. Trata la presión externa y la memoria aprendida como
estimaciones, no como una medición perfecta de cada proceso.

## 4. Memoria y ranuras

`singleMiB` reserva la memoria del proceso en una GPU; `splitMiB` expresa un
vector por UUID para una carga repartida. Mide pesos, caché y buffers en tu
propio entorno y añade margen. Tras una carga, el router puede aprender un uso
mayor por GPU y firma efectiva de proceso. Los slots publicados toman el último
`-np` o `--parallel` positivo del comando expandido; si no hay uno válido, usan
el límite de concurrencia del modelo o el valor de respaldo.

### Conversaciones y copias

Cada petición lleva su conversación completa, así que cambiar de GPU nunca
mezcla ni pierde contexto: solo obliga a leerlo otra vez. Para evitarlo:

- El router reconoce una conversación por cómo empieza y la devuelve a la copia
  y a la ranura que la atendió. Si esa copia está ocupada, espera solo mientras
  cueste menos que volver a leer, según los tiempos medidos.
- Una ranura recuerda una conversación. Si hay más conversaciones a la vez que
  ranuras, alguna se vuelve a leer.
- Para recordar más sin atender más a la vez, sube las ranuras y limita las
  peticiones simultáneas:

```yaml
models:
  example:
    cmd: 'llama-server --model /path/to/model.gguf --port ${PORT} -np 4 -c 131072'
    concurrencyLimit: 2
```

  Cada ranura recibe `-c` dividido entre `-np`: aquí, 32768 tokens. Con
  `--kv-unified` comparten toda la memoria de contexto, pero cada petición se
  vuelve más lenta cuanto más contexto guardan las demás, aunque estén en
  reposo. Mídelo con conversaciones de tamaño real antes de usarlo.

### Un modelo, varios nombres

Registra una sola vez cada fichero. Dos registros del mismo GGUF ocupan dos GPU
y no dejan sitio a la segunda copia. Un nombre adicional puede cambiar los
valores por defecto; con `?`, la petición puede elegir otro:

```yaml
    filters:
      setParamsByID:
        example-rapido:
          chat_template_kwargs.enable_thinking?: false
```

El cliente activa o desactiva el razonamiento con
`"chat_template_kwargs": {"enable_thinking": true}`.

## 5. Configuración de ejemplo

Los UUID siguientes son ficticios; sustitúyelos por los del equipo. Las
capacidades explícitas son presupuestos de ejemplo en MiB.

```yaml
routing:
  router:
    use: capacity
    settings:
      capacity:
        placement:
          queueTimeoutSeconds: 120
          evictionPolicy: lru
          gpus:
            - {uuid: GPU-11111111-1111-1111-1111-111111111111, capacityMiB: 24576, marginMiB: 512}
            - {uuid: GPU-22222222-2222-2222-2222-222222222222, capacityMiB: 24576, marginMiB: 512}
  scheduler:
    use: fifo
    settings:
      fifo:
        serialLoads: true
models:
  example:
    cmd: 'llama-server --model /path/to/model.gguf --port ${PORT} -np 2'
    placement:
      singleMiB: 18000
```

La configuración es estricta: las claves desconocidas producen un error. Valida
el archivo con `llama-swap -config config.yaml -validate` antes de usarlo. El
valor cero de `queueTimeoutSeconds` selecciona el valor predeterminado de 120 s;
`maxQueuedRequestsPerModel` limita las peticiones en espera y por defecto es 10.

## 6. Funciones opcionales

- `maxReplicas: 2` habilita una segunda copia de un modelo de una sola GPU si
  hay un destino apto y la política predice suficiente ahorro o se alcanza
  el umbral de peticiones en espera. Las opciones
  `replicaMinSavingsSeconds`, `replicaQueueThreshold` y `replicaTTLSeconds`
  controlan admisión y tiempo de inactividad. Por ejemplo, con umbral 4,
  cuatro esperas del mismo modelo lógico permiten la copia aunque el ahorro
  medido sea insuficiente. El valor cero desactiva el umbral.
- Las políticas `auto`, `prefer`, `force` y `split`, la vista previa y el
  traslado, y la reasignación de peticiones se describen en
  [placement-api](../development/placement-api.md).
- `X-Llama-Swap-GPU` y `X-Llama-Swap-Context-Tokens` requieren credencial y
  permisos separados `allowHeaderFlag`. El segundo también requiere un
  `placement.maxContextTokens` positivo y no puede superar ese límite.
- `GET /api/placement` presenta las GPU, instancias, peticiones y movimientos.

## 7. Gestor y ayuda

Model Manager busca y descarga GGUF, estima memoria, registra o edita modelos y
permite gestionar archivos. Los cambios de configuración requieren que el
servidor esté inactivo, se validan y se guardan con copia de seguridad antes
de solicitar la recarga. Consulta [su guía](../kb/guides/operations/model-manager.md)
para conocer las condiciones de cada operación.

El chat de ayuda puede consultar documentación y herramientas disponibles; el
acceso al gestor usa su propio permiso y la clave no se incluye en el prompt.

### Qué sabe hacer cada modelo

Al registrar un modelo se rellenan sus capacidades (llamadas a funciones,
razonamiento, imagen, audio, embeddings y reordenación) con lo que indican el
fichero, su proyector y su repositorio de Hugging Face. También se guardan las
etiquetas del repositorio en `metadata.source`.

En el editor de un modelo ya registrado hay dos botones:

- **Leer repositorio** vuelve a copiar las etiquetas y marca lo que declaran.
- **Preguntar al modelo** le envía peticiones reales y comprueba las respuestas.
  Carga el modelo si hace falta, y eso puede descargar otro.

Nada se guarda hasta que revisas los cambios.

## Voz y transcripción

El planificador coloca cualquier servidor que use una sola GPU, no solo los de
llama.cpp. Sirve para pasar de audio a texto y de texto a audio:

```yaml
models:
  whisper:
    cmd: whisper-server --port ${PORT} -m whisper.bin --inference-path /v1/audio/transcriptions --convert
    checkEndpoint: /health
    capabilities: {in: [audio], out: [text]}
    ttl: 600
    placement: {singleMiB: 2560}
  voz:
    cmd: python servidor-tts.py --port ${PORT}
    checkEndpoint: /health
    capabilities: {in: [text], out: [audio]}
    ttl: 300
    placement: {singleMiB: 6144}
```

Los clientes usan `/v1/audio/transcriptions` y `/v1/audio/speech` con el nombre
del modelo. El comando debe arrancar el servidor directamente: no se admiten
shells ni contenedores, porque la GPU elegida no llegaría al servidor.

## 8. Recarga y diagnóstico

La recarga bloquea temporalmente la entrada de nuevas peticiones mientras
drena las activas, hasta el plazo de apagado; después sustituye el servidor y
detiene los procesos anteriores antes de ejecutar las precargas del nuevo. El
seguimiento del hash evita eventos redundantes del observador con contenido
idéntico. El campo
`clientIP` del log usa la dirección directa `RemoteAddr`, no `X-Forwarded-For`.
La fuente de actividad puede mostrar cabeceras reenviadas con el prefijo `xff:`;
esos datos pueden ser falsificados y no son la identidad del cliente.

Consulta `/api/placement`, los logs y el estado del driver si una carga queda
encolada. La disponibilidad de hardware y los permisos del driver no se
comprueban completamente al validar un archivo de configuración.
