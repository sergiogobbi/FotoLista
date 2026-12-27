# FotoLista

Aplicación nativa de escritorio para Windows (escrita en **Go puro**) que convierte lotes de fotos **HEIC / HEIF a JPG** completamente en local, sin subir ningún archivo a internet y sin modificar nunca los originales.

## Características

- **100 % local y autónomo**: integra su propio decodificador HEIC dentro de `FotoLista.exe` (sin depender de códecs externos ni conexión a internet).
- **Interfaz nativa de Windows (Win32)** ligera, con soporte HiDPI y arrastrar y soltar.
- **Archivos sueltos y carpetas con subcarpetas**: replica la estructura de subcarpetas en la carpeta de destino.
- **Protección total de archivos**:
  - Los originales `.heic`/`.heif` nunca se modifican ni se eliminan.
  - Los `.jpg` que ya existen en destino se omiten automáticamente sin sobrescribir.
  - Escritura atómica mediante archivos temporales para evitar JPG incompletos si se cancela.
- **Calidad y privacidad**:
  - Control deslizante de calidad JPG (`1–100`, por defecto `90`).
  - Corrección automática de orientación y conservación de metadatos EXIF y fecha de archivo, con casilla opcional para **eliminar EXIF y GPS por privacidad**.

## Uso rápido

Ejecuta directamente `FotoLista.exe`:

1. Pulsa **Añadir fotos...**, **Añadir carpeta...** o arrastra fotos/carpetas sobre la ventana.
2. Elige la **Carpeta de destino**.
3. Ajusta la **Calidad JPG** y, si quieres, marca **Eliminar metadatos EXIF y GPS por privacidad**.
4. Pulsa **Convertir a JPG**.

## Compilación y pruebas desde el código fuente

Requiere Go (sin CGO ni compilador C):

```powershell
# Ejecutar pruebas
go test -v -tags=nodynamic ./...

# Compilar ejecutable Windows sin ventana de consola
$env:CGO_ENABLED = "0"
go build -tags=nodynamic -ldflags="-H=windowsgui -s -w" -o FotoLista.exe ./cmd/fotolista
```
