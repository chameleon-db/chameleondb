# Guía rápida

> Traducción de la [versión en inglés](../en/quick_start.md). Si hay diferencias, prevalecen el inglés y el sitio de documentación.

Creá un proyecto, declará un schema, mirá el SQL y registrá la primera versión. Es una versión corta; la guía completa, con todas las opciones, está en https://docs.chameleondb.dev/quickstart (en inglés).

## Requisitos

- PostgreSQL, en ejecución. Los tests de integración corren contra PostgreSQL 16; otras versiones todavía no están verificadas.
- Linux, macOS o Windows. Ver https://docs.chameleondb.dev/installation.

## Instalar

En Linux y macOS:

```bash
curl -sSL https://chameleondb.dev/install | sh
chameleon version
```

El script compara el archivo descargado con el `.sha256` publicado en el release. Eso detecta una descarga corrupta; no protege contra un release comprometido.

## Crear un proyecto

```bash
mkdir my-app && cd my-app
chameleon init
```

`init` crea `.chameleon/`, `.chameleon.yml` y un schema de ejemplo en `schemas/example.cham`. El Schema Vault se crea con tu primer `migrate --apply`.

## Validar y previsualizar

```bash
export DATABASE_URL="postgresql://user:password@localhost:5432/mydb"
chameleon validate schemas/example.cham
chameleon migrate --dry-run
```

`--dry-run` muestra el SQL y no escribe nada. Leelo antes de aplicarlo.

## Aplicar

Usá una base vacía o descartable. `migrate --apply` solo crea tablas, y ChameleonDB no tiene rollback ni backups: hacé tu propio backup antes.

```bash
chameleon migrate --apply
```

Después del primer apply exitoso, el vault queda en modo `readonly` y las migraciones siguientes se rechazan hasta que definas una contraseña de modo y pases a `standard`. En una terminal, `--apply` te ofrece hacerlo; las opciones para scripts están en el sitio de documentación.

## Ver el resultado

```bash
chameleon status
chameleon verify
```

`verify` recalcula el hash de cada snapshot y termina con código `5` si alguno cambió.

## Próximos pasos

- [Modelo de seguridad](SECURITY.md): leelo antes de apoyarte en el vault o en los modos.
- Comandos, lenguaje de schemas y librería Go: https://docs.chameleondb.dev
