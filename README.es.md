# nchat

[English](README.md) · Español

nchat es un cliente de mensajería para terminal en Linux y macOS, compatible con Telegram, WhatsApp y Signal.

<p align="center">
  <img alt="Captura de nchat" src="doc/screenshot-nchat.png" width="738"><br>
  <sub>nchat con el tema pastel-blue. Consulta los <a href="https://github.com/d99kris/nchat/wiki/Themes">temas disponibles</a>.</sub>
</p>

Este documento presenta las funciones principales, la instalación y la lectura de mensajes en voz alta. La [documentación en inglés](README.md) contiene la referencia completa de configuración, opciones de compilación y preguntas frecuentes.

## Funciones

- Enviar y recibir mensajes con formato Markdown; responder, editar, eliminar y reenviar mensajes.
- Mencionar personas en grupos y añadir reacciones.
- Abrir y guardar documentos, imágenes y videos.
- Consultar indicadores de lectura, edición, conexión y escritura.
- Buscar mensajes, archivar o fijar chats y saltar a conversaciones no leídas.
- Usar historial en caché, exportación de texto y notificaciones de escritorio.
- Personalizar temas y atajos de teclado.
- Leer el mensaje seleccionado en voz alta mediante un atajo opcional.

## Instalación

La instalación rápida del binario precompilado para Linux y macOS utiliza:

```sh
curl -fsSL https://raw.githubusercontent.com/d99kris/nchat/master/utils/install.sh | bash
```

En macOS también puedes instalar la versión estable con Homebrew:

```sh
brew tap d99kris/nchat
brew install nchat
```

En Arch Linux se ofrecen `nchat`, `nchat-git` y `nchat-bin` en AUR. Consulta la [guía original de instalación](README.md#install-using-package-manager) para otras opciones, plataformas compatibles y desinstalación.

## Compilar desde el código fuente

```sh
git clone https://github.com/d99kris/nchat
cd nchat
./make.sh deps
./make.sh build
./make.sh install
```

La primera compilación puede tardar, especialmente por la biblioteca de Telegram. El prefijo de instalación puede cambiarse mediante `NCHAT_PREFIX`. Consulta las [dependencias y opciones de compilación](README.md#build-from-source); para activar Signal, revisa la [guía de Signal](doc/SIGNAL.md).

## Primeros pasos

Configura una cuenta con:

```sh
nchat --setup
```

Selecciona el protocolo, introduce el número con código de país y sigue el método de autenticación indicado. Para añadir otra cuenta, sal de nchat y repite el proceso. Para quitar una cuenta, ejecuta `nchat --remove`.

Entre las opciones de línea de comandos están `--help` para mostrar la ayuda, `--confdir` para cambiar el directorio de configuración, `--theme` para elegir un tema y `--export` para exportar el historial. La [referencia de uso](README.md#usage) enumera todas las opciones.

## Atajos principales

Los siguientes son los valores predeterminados; pueden cambiarse en `~/.config/nchat/key.conf`.

| Tecla | Acción |
| --- | --- |
| Flecha arriba | Seleccionar un mensaje |
| Tab / Shift+Tab | Cambiar a la conversación siguiente / anterior |
| Ctrl+F | Ir a una conversación no leída |
| Ctrl+G | Mostrar u ocultar la ayuda |
| Ctrl+Q | Salir |
| Ctrl+T | Enviar un archivo |
| Ctrl+X | Enviar un mensaje o responder al seleccionado |
| Ctrl+V | Abrir el archivo adjunto del mensaje seleccionado |
| Ctrl+R | Descargar el archivo adjunto seleccionado |
| Alt+S | Añadir o quitar una reacción al mensaje seleccionado |
| Alt+W | Abrir el texto seleccionado en un visor externo |

Para el listado completo, consulta los [comandos interactivos](README.md#usage). En una terminal, `Esc` seguido de una tecla también puede sustituir a Alt.

## Lectura de mensajes en voz alta

Esta función es opcional y está desactivada por defecto. Para asignar **Alt+S** a la lectura, edita `~/.config/nchat/key.conf` y añade o actualiza estas líneas:

```ini
react=\33\123
speak_msg=\33\163
```

Así, las reacciones pasan a **Alt+Shift+S**. Reinicia nchat, selecciona un mensaje y pulsa Alt+S. La lectura anuncia la plataforma, el remitente y el texto; también identifica imágenes, GIF y documentos cuando hay metadatos disponibles. Los adjuntos desconocidos se anuncian de forma genérica. Los audios y videos no se describen como imágenes o documentos.

La voz se reproduce en segundo plano para que puedas seguir usando nchat. Pulsa de nuevo el atajo mientras habla para detenerla. Hay una pausa de medio segundo antes y después de la reproducción.

En macOS se utiliza `say`. En Linux se busca `espeak-ng` y, si no está disponible, `espeak`. También se requiere Python 3. Si no hay un motor compatible, nchat muestra una notificación que recomienda instalar uno; si no está disponible el comando de notificación de escritorio, intenta usar una notificación de la terminal. El texto del mensaje se procesa localmente mediante el motor seleccionado.

## Configuración y seguridad

Los archivos de configuración y los datos de usuario se guardan en `~/.config/nchat` por defecto. Las opciones de interfaz se encuentran en `ui.conf` y los atajos en `key.conf`; la [referencia completa](README.md#configuration) describe sus valores.

Los permisos predeterminados restringen el acceso a los archivos, pero cualquier persona que acceda a tus archivos privados también puede acceder a los datos de nchat. Considera cifrar el disco y evitar copias de seguridad sin cifrar del directorio de configuración.

Para resolver problemas, consulta [Debugging](doc/DEBUGGING.md). También está disponible el [grupo de Telegram de nchat](https://t.me/nchatusers).

## Contribuciones

nchat está en modo de mantenimiento. Antes de proponer una función, revisa el [alcance del proyecto](doc/SCOPE.md) y sus [instrucciones para contribuir](doc/CONTRIBUTING.md).
