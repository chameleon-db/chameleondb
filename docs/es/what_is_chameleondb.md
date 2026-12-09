# ¿Qué es ChameleonDB?

> Traducción de la [versión en inglés](../en/what_is_chameleondb.md). Si hay diferencias, prevalece el inglés.

ChameleonDB te ayuda a mantener una relación confiable entre el schema que declarás, los cambios que le hacés y el estado real de tu base de datos PostgreSQL.

**Estado: alpha.** No tuvo una auditoría independiente. No la uses con entradas no confiables ni con datos de producción. Ver [SECURITY.md](../../SECURITY.md).

## Qué hace hoy

- Declarás entidades, campos y relaciones en archivos `.cham`. ChameleonDB los parsea y verifica los tipos.
- Genera migraciones para PostgreSQL. Podés ver el SQL (`chameleon migrate --dry-run`) antes de que toque una base de datos. Las migraciones solo crean: no modifican ni eliminan tablas existentes.
- Registra cada versión del schema en un **Schema Vault** local, con un digest del schema (la identidad del contenido) y un hash SHA-256 de cada snapshot. La CLI los revisa antes de migrar y se detiene si un snapshot fue modificado fuera de la herramienta.
- Tiene cuatro **modos de integridad** que hacen que la CLI se niegue a aplicar un cambio de schema por error.
- Puede generar un schema a partir de una base PostgreSQL existente (`chameleon introspect`).
- Ofrece una librería para Go que consulta y escribe datos, con protecciones de escritura. Esta parte es un componente de apoyo.

## Qué no es

- No es un motor de base de datos. No almacena datos y solo funciona con PostgreSQL.
- No es control de acceso. El vault y los modos protegen contra accidentes y contra ediciones hechas fuera de la herramienta. Lo que hace cumplir el acceso son los roles de la base de datos y los permisos del sistema operativo. Ver el [modelo de seguridad](SECURITY.md).
- Todavía no compara una base de datos real con tu schema, no modifica tablas existentes y no tiene rollback ni backups.

## Hacia dónde va

El objetivo cercano es que el cambio de schema sea observable y revisable: saber en qué se diferencia una base de lo que creés que tiene, y revisar cada cambio junto con su riesgo. Es un plan, no una descripción del código actual. Ver la [definición del producto](../product-definition.md) (en inglés) y el roadmap público en https://chameleondb.dev.

## Próximos pasos

- [Guía rápida](quick_start.md)
- Referencia completa: https://docs.chameleondb.dev
