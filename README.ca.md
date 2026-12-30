# goisam-gui

[English](README.md) · **Català**

Aplicació d'escriptori per gestionar bases de dades [goisam](https://github.com/jncss/goisam): obre
qualsevol fitxer, sense conèixer-ne les estructures de Go. Està feta amb [Wails](https://wails.io).
Per al terminal hi ha [goisam-tui](https://github.com/jncss/goisam-tui), que fa el mateix.

![Els registres d'una taula, només els d'un client, amb un de sencer al costat](docs/records-ca.png)

- **Registres**: recórrer taules de qualsevol mida, filtrar per qualsevol camp, ordenar per qualsevol
  índex, afegir, editar, copiar i esborrar, i seguir les referències entre taules en els dos sentits.
- **Estructura**: fer, buidar i esborrar taules i canviar-ne el nom; afegir, esborrar i canviar el nom de
  camps i índexs; posar referències.
- **Fitxer**: comprovar, fer còpies de seguretat i restaurar-les, i compactar; bolcar en JSON i
  carregar-ho; convertir els fitxers de la versió anterior del format.
- **Assistent**: preguntar a Claude sobre les dades, o demanar-li codi Go per treballar-hi, amb la vostra
  subscripció.

## Instal·lar-la

Cal Go 1.26 o posterior. La interfície és dins del programa: no cal Node.

```bash
git clone https://github.com/jncss/goisam-gui
cd goisam-gui
make            # o make install; al Linux, make desktop la posa a ~/.local/bin i al menú
```

| Sistema | Què més cal |
|---|---|
| Linux | GTK 4 i WebKitGTK 6 |
| macOS | Les eines de línia d'ordres de Xcode |
| Windows | WebView2, que Windows 11 ja porta |

Al Linux, `make` fa servir cgo si hi ha els paquets de desenvolupament (`gtk4-devel webkitgtk6.0-devel`
a Fedora, `libgtk-4-dev libwebkitgtk-6.0-dev` a Debian i Ubuntu). Si no hi són, compila amb l'etiqueta
`purego`, que només necessita les biblioteques. Wails encara en diu experimental; amb `make CGO=1` o
`make CGO=0` se'n tria una.

Sense make: `go build -tags production .`, o
`CGO_ENABLED=0 go build -tags production,purego .`

```
goisam-gui [-ro] [-lang en|ca] [fitxer]
goisam-gui -version
```

| Opció | |
|---|---|
| `-ro` | Obre el fitxer només per llegir |
| `-lang` | `en` o `ca`. Si no es diu, l'idioma del sistema si és un d'aquests |
| `-version` | Diu la versió de l'aplicació i la de goisam. També surten a la primera pantalla i a la informació del fitxer |

## L'assistent

Pregunteu en català: «quins clients no han comprat res enguany?», «escriu un programa que exporti les
factures a CSV». Ell sol mira l'estructura, filtra, suma i agrupa, i mostra què ha llegit. El codi surt de
les taules reals i de la guia de goisam, i es pot copiar o desar.

Funciona amb [Claude Code](https://claude.com/claude-code), el programa d'Anthropic, i el compte amb què hi
heu iniciat la sessió: n'hi ha prou amb una subscripció a Claude, i el que pregunteu compta dins dels seus
límits. Aquí no cal configurar res. Es busca al `PATH`, a les carpetes habituals i a l'extensió del VS Code,
que en porta un. Si no heu iniciat la sessió, es fa amb `claude auth login`.

- **No pot canviar el fitxer**, ni executar ordres, ni llegir altres fitxers: només té tres eines, per veure
  l'estructura, consultar i llegir la guia. Els programes que escriu no s'executen: llegiu-los abans.
- **Els registres que llegeix s'envien a Anthropic.** Fins que no pregunteu, no s'envia res. A més, Claude
  Code desa les converses en aquest ordinador, a la seva carpeta.
- **No es fan servir les claus de l'API**, encara que hi hagi `ANTHROPIC_API_KEY`, per no pagar per ús sense
  voler.
- Es pot equivocar. A cada resposta hi ha què ha demanat a la base de dades.

## Tecles

| | |
|---|---|
| `↑` `↓` `RePàg` `AvPàg` `Inici` `Fi` | Recórrer els registres |
| `←` `→` | Seleccionar un camp |
| `Retorn`, o doble clic | Editar el registre |
| `Ctrl+N` | Afegir un registre |
| `Supr` | Esborrar-lo |
| `Ctrl+C` | Copiar el valor |
| `Ctrl+F` | Filtrar pel camp seleccionat; els filtres se sumen |
| `Alt+←` | Tornar al que es veia abans |
| `F5` | Tornar a llegir les dades |
| `Ctrl+O` | Obrir un fitxer |
| `Ctrl+I` | Preguntar a l'assistent |

Al macOS també serveix `Cmd` en lloc de `Ctrl`. El botó dret mostra què es pot fer amb un valor, un camp o
una taula. Un clic al nom d'un camp ordena per aquell camp, si hi ha un índex que hi comenci.

## Convé saber

- **Altres programes.** El fitxer s'obre en
  [mode compartit](https://github.com/jncss/goisam/blob/master/docs/ca/07-file.md), i els programes que
  també facin servir `Options.Shared` hi poden treballar alhora. Si un programa el té obert sense
  `Shared`, aquí no es pot obrir, ni al revés. Al costat de la base de dades queda un fitxer `-readers`.
- **Els canvis es desen a l'instant**, cadascun en una transacció. Si un altre programa ha canviat un
  registre des que es va mostrar, no se sobreescriu ni s'esborra.
- **No es pot desfer.** Per buidar o esborrar una taula, o esborrar un camp, cal escriure'n el nom.
- **Els fitxers nous no en substitueixen mai cap altre**, digui el que digui la finestra per triar-los.
- **No es crida `Validate`**: aquí no es coneixen les regles que un programa té a les estructures de Go.
- **Les dates** són en UTC. goisam les desa com a `int64`, i des de la 0.18 el fitxer marca quins camps
  són dates. Els que no tenen la marca es mostren com a dates si tots els seus valors ho semblen. El botó
  dret al nom d'un camp només canvia com es mostra. La marca, que també veuen els altres programes, es
  canvia a l'estructura; si un programa Go obre la taula amb una estructura, torna a ser la que aquesta
  diu.
- **Les operacions llargues** es poden aturar. Les que fan un fitxer no en deixen cap a mitges.
- La clau primària d'un registre no es pot editar: feu-ne una còpia i esborreu l'antic.
- Les taules noves tenen una clau d'un sol camp. Les de clau composta es poden fer servir, però no fer aquí.
- **El tema** és el del sistema, clar o fosc. Es canvia amb el botó de la lluna. Al Windows i al macOS, la
  barra de títol no canvia fins que es torna a obrir l'aplicació.
- El tema i la llista de fitxers recents són a la carpeta de configuració de l'usuari, a
  `goisam-gui/settings.json` i `goisam-gui/recent.json`.

## Com està feta

`internal/manager` té tot el que fa l'aplicació, en Go i sense Wails, amb els tests. `ui` és la pàgina de
la finestra: mòduls de JavaScript que el navegador llegeix tal com són. `main.go` ho ajunta.

L'assistent executa `claude -p`, i li dona les eines amb un servidor del Model Context Protocol que només
escolta en aquest ordinador, amb una clau, mentre respon. `internal/manager/guide` és una còpia de la guia de
goisam: després de canviar-ne la versió a `go.mod`, `make guide` la torna a copiar.

`make check` fa les comprovacions de la CI, i `make help` mostra la resta.

## Llicència

[MIT](LICENSE)
