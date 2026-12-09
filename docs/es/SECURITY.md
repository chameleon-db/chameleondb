# Modelo de seguridad: qué garantiza ChameleonDB y qué no

> Traducción de la [versión en inglés](../en/SECURITY.md). Si hay diferencias, prevalece el inglés. Los ADRs enlazados están en inglés.

Este documento dice contra qué protegen el Schema Vault y los modos de integridad, para qué amenazas fueron diseñados y cuáles no cubren. Sigue el [ADR-0002](../adr/0002-honest-claims-policy.md) (toda afirmación necesita una implementación o un test) y el [ADR-0013](../adr/0013-mode-and-password-threat-model.md) (modos y contraseña). El README, la ayuda de la CLI y el sitio web no deben afirmar más de lo que dice esta página. Si lo hacen, es un bug: avisanos.

Para reportar una vulnerabilidad, ver [SECURITY.md en la raíz del repositorio](../../SECURITY.md).

**Estado:** ChameleonDB es software alpha. No tuvo una auditoría independiente y no afirma cumplir ninguna norma ni certificación. No uses el alpha actual con entradas no confiables ni con datos de producción.

## En un párrafo

ChameleonDB guarda **archivos locales** que describen el historial de tu schema y los revisa para detectar **cambios inesperados**. También tiene **modos** que hacen que la CLI se niegue a aplicar una migración por error. Ambas cosas son protecciones contra accidentes y contra ediciones hechas fuera de la herramienta. Ninguna es control de acceso: no frenan a quien puede escribir en el directorio del proyecto, ejecutar la CLI como el usuario del proyecto o conectarse a la base con las credenciales correctas. Quien hace cumplir el acceso son los roles de la base de datos y los permisos del sistema operativo.

## Qué hace cada parte

| Parte | Qué hace | Qué no hace |
|-------|----------|-------------|
| **Schema Vault** (`.chameleon/vault/`) | Guarda cada versión registrada del schema como snapshot, con su hash SHA-256 y un digest del schema. `verify`, `migrate` y el motor Go al iniciar recalculan el hash de cada snapshot y se detienen si no coincide. | No impide ediciones. No detecta una edición que también reescriba el hash, el digest, el manifiesto y el log. |
| **Digest del schema** (`chm1:sha256:...`) | Identifica el contenido de un schema sin importar comentarios, formato ni orden de declaración. | No es una firma. Dice si dos schemas son iguales, no quién los escribió. |
| **Modos de integridad** (`mode.json`) | `readonly` hace que `migrate` e `introspect` se nieguen a correr después del primer apply exitoso. Subir el modo pide una contraseña. | No es control de acceso. No afecta las consultas ni las mutaciones por la API de Go. `privileged` y `emergency` hoy se comportan como `standard`. |
| **Contraseña de modo** (`mode_auth.json`) | Verificador Argon2id. Cambiar una contraseña existente requiere la actual. | Ver "Brechas conocidas": borrar el archivo permite definir una contraseña nueva. |
| **Chequeo de consistencia de modo** | `verify`, `migrate` y el motor Go al iniciar comparan `mode.json` con el último modo registrado en `integrity.log` y reportan una diferencia como fallo de integridad. | No detecta la edición de ambos archivos. |
| **Log de eventos** (`integrity.log`) y **journal** | Registros en texto plano de lo que hizo la CLI, con fecha y hora. Sirven para reconstruir lo ocurrido. | No son a prueba de manipulación: son archivos comunes que cualquiera con permiso de escritura puede editar o borrar. El journal está ignorado por git y es local a cada máquina. No son un registro legal ni de cumplimiento. |
| **Motor Go** (`engine.NewEngine`, `NewEngineAt`) | Carga el schema desde `.chameleon/state/schema.merged.cham` después de verificar el vault. | Ver la sección siguiente. |

## Modelo de amenazas

Quién puede hacer qué, y qué hace ChameleonDB al respecto.

| Escenario | Resultado |
|-----------|-----------|
| Un compañero o una herramienta edita por error un snapshot (`versions/vNNN.json`) o su archivo de hash | **Se detecta** con `verify`, `migrate` y el motor al iniciar. El comando se detiene y nombra la versión. |
| Se edita `mode.json` a un modo menos restrictivo y no se toca `integrity.log` | **Se detecta** (chequeo de consistencia de modo). |
| Alguien edita `mode.json` **y** `integrity.log` | No se detecta. El log es un archivo de texto plano. |
| Alguien edita un snapshot **y** su archivo de hash, el digest y la entrada del manifiesto | No se detecta. Los hashes se guardan junto a lo que cubren. |
| Se edita `.chameleon/state/schema.merged.cham` después del último `migrate` | `verify` lo reporta (el archivo combinado ya no tiene el digest de la versión actual). El motor Go lee este archivo al iniciar y **no** lo compara con el vault. |
| Un programa Go usa la API exportada para cargar un schema propio (`NewEngineForCLI`, `LoadSchemaFromString`) | No se impide. Esas funciones existen para la CLI y los tests; que `NewEngine` cargue solo desde el vault es una convención de ese constructor, no una barrera. |
| Alguien con permiso de escritura en `.chameleon/` borra `mode_auth.json` y define una contraseña nueva | Es posible. Ver "Brechas conocidas". |
| Alguien que puede ejecutar `chameleon` como el usuario del proyecto cambia el modo con la contraseña en el entorno (`CHAMELEON_MODE_PASSWORD`) | Se permite: para eso es la contraseña. Quien tiene la contraseña tiene el modo. |
| Alguien con credenciales de la base ejecuta SQL directamente | **Fuera** de ChameleonDB. Ni el vault ni los modos lo ven. |
| Alguien intercepta la conexión entre ChameleonDB y PostgreSQL | Depende de `sslmode`. El valor por defecto es `prefer`, que no verifica el certificado. Ver "Conexión a la base de datos". |
| Una aplicación envía valores no confiables a una consulta o mutación | Los valores se envían como parámetros enlazados; los nombres de tablas y columnas se validan contra el schema y se entrecomillan. Esto no es una afirmación sobre el resto de la aplicación. |
| Alguien con root en la máquina | Fuera del modelo. |

## Qué garantiza ChameleonDB

Cada punto dice cómo se verifica.

- **Un snapshot modificado se reporta.** Si un archivo de versión, su archivo de hash o su entrada del manifiesto ya no coinciden, `verify` termina con código `5` y `migrate` se detiene antes de leer tu schema. Testeado en `pkg/vault` y en los tests end-to-end de la CLI.
- **Un cambio de modo fuera de la CLI se reporta** cuando el log no fue editado junto con él. Testeado en `pkg/vault` (`mode_consistency_test.go`).
- **`readonly` detiene `migrate` después del primer apply exitoso, e `introspect` una vez que existe el vault,** con código de salida `4` (`mode_blocked`). Testeado en los tests end-to-end de la CLI y en los de integración.
- **Las previsualizaciones no escriben nada.** `migrate` sin `--apply` no crea el vault, no registra una versión ni se conecta a la base. Testeado.
- **Una contraseña de modo existente no se puede reemplazar sin la actual** mediante `config auth set-password`. El verificador es Argon2id con los parámetros mínimos de OWASP. Testeado en `pkg/vault` (`mode_auth_test.go`).
- **La herramienta no crea backups y no tiene rollback.** Lo avisa cuando aplicás una migración. Hacé tu propio backup (`pg_dump`) antes.

## Qué no garantiza ChameleonDB

- No frena a quien puede escribir en `.chameleon/`, ejecutar la CLI como vos o llegar a la base.
- No prueba quién cambió qué. `author` en el manifiesto es la variable de entorno `USER`.
- No guarda registros que sirvan como pista de auditoría, como evidencia ni para un régimen de cumplimiento.
- No protege una contraseña robada, una contraseña en el historial del shell o en un log de CI, ni una máquina ya comprometida.
- Todavía no compara una base de datos real con tu schema. Una tabla creada por una versión anterior, o modificada a mano, puede diferir del schema sin ningún aviso.
- No modifica tablas existentes. `migrate` solo crea.
- No hace cumplir roles ni permisos en PostgreSQL.

## Brechas conocidas

Están identificadas y escritas; ninguna es una sorpresa.

- **El estado del modo no está firmado.** Editar `mode.json` e `integrity.log` juntos pasa inadvertido. Un estado de modo firmado es una dirección del ADR-0013 (H1), no un compromiso, y requiere un spike.
- **`mode_auth.json` está ignorado por git a propósito** (un clon nuevo no lo tiene). Por eso borrarlo y definir una contraseña nueva funciona. Tratá la contraseña como una protección contra accidentes.
- **El motor Go no compara el schema combinado con el vault** al iniciar.
- **Los vaults creados antes de que el modo inicial se registrara en el log** no se revisan por ediciones de modo.
- **`privileged` y `emergency` se comportan como `standard`.** No tienen controles extra ni registran nada extra.
- **Los permisos de archivos siguen el umask del proceso.** La CLI crea directorios con `0755` y archivos con `0644`, salvo `mode_auth.json` (`0600`). Si la máquina es compartida, restringí `.chameleon/` por tu cuenta (`chmod -R go-rwx .chameleon`).
- **El journal registra `tables_created=0` en cada apply** (bug conocido, registrado como issue).

## Conexión a la base de datos

La CLI y la librería Go leen `sslmode` y los demás parámetros `ssl*` de la cadena de conexión. Sin `sslmode` el valor por defecto es `prefer`: TLS cuando el servidor lo ofrece, sin verificar el certificado, y texto plano en caso contrario. Para una base a la que llegás por una red que no controlás, usá `sslmode=verify-full` y `sslrootcert`. Antes de v1.4.0-alpha la librería Go ignoraba `sslmode` y se conectaba en texto plano. Ver [Conexión a la base de datos y TLS](../cli-reference.md#database-connection-and-tls) (en inglés).

Mantené la cadena de conexión fuera de los archivos: usá `DATABASE_URL` en el entorno y `${DATABASE_URL}` en `.chameleon.yml`, que es lo que escribe `init`. Mantenela también fuera de todo lo que pueda leer un agente de IA, salvo que quieras que tenga esas credenciales.

## Qué commitear y qué ignorar

`init` escribe `.chameleon/.gitignore`:

- **Ignorado:** `state/`, `journal/`, `backups/` y `vault/mode_auth.json`.
- **Commitear:** `.chameleon.yml`, `schemas/` y `.chameleon/vault/` (`manifest.json`, `mode.json`, `integrity.log`, `versions/`, `hashes/`).

Commitear el vault es lo que te da un historial que otras personas pueden revisar: revisá los cambios en `.chameleon/vault/` en los pull requests y corré `chameleon verify` en CI. Sin control de versiones, nadie más que vos puede darse cuenta de que se reemplazó el vault completo.

## Recomendaciones

1. Usá roles de PostgreSQL para lo que deba hacerse cumplir: un rol que solo lea para la aplicación y otro distinto para las migraciones.
2. Mantené producción en `readonly` y cambiá el modo mediante un proceso revisado.
3. Definí una contraseña de modo. No la guardes en archivos que se commitean. En CI, pasá `CHAMELEON_MODE_PASSWORD` como secreto enmascarado, no en la línea de comandos.
4. Corré `chameleon verify` en CI y tratá el código de salida `5` como un fallo.
5. Commiteá el vault y revisá sus diffs.
6. Hacé un `pg_dump` antes de aplicar una migración.
7. Restringí los permisos de `.chameleon/` en máquinas compartidas.

## Si `verify` falla

1. No corras `migrate`. Leé qué versión falló.
2. Compará con el control de versiones: `git log -p .chameleon/vault/`.
3. Restaurá los archivos del vault desde el control de versiones o desde tu propio backup. ChameleonDB no tiene backup del vault y no puede repararlo.
4. Volvé a correr `chameleon verify`.
5. Si el cambio no lo hizo alguien que conocés, tratá la máquina y las credenciales como sospechosas: esa decisión es tuya; la herramienta no puede tomarla.
