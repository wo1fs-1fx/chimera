package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Which game a message asks for. There's one kind that all computers can make together: a pixel game seen from the side, whose hero
// runs from left to right by himself while one has him jump and shoot (hydra_game/frame.js). On the evening of Dec 30 2026 every
// game that was asked for became one of these, also a zombie game "in threejs": the model that was asked for the way had picked it,
// and nothing held that against the message. So a program looks first (sideGameAsked). For any other kind the way isn't among those a
// model can pick, one computer makes the game, and the line under it says why (gameAlone).
//
// A message that counts the worlds and the monsters of such a game means one, and nobody has to be asked (meansGame): "two worlds,
// four monsters and two weapons" had gone to one computer, since the model that was asked took it for a small game (Dec 29 2026).
// All that's between the two is asked about (askWay).
//
// The words are those of the five languages that hydra_game_asks.go reads.

// gameLooks are words between a game and what it's one of: "un juego retro de cartas".
const gameLooks = `(?:[ -][\pL\d]+){0,3}`

// gameWords is a pattern for any of these, each standing by itself.
func gameWords(lists ...string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[^\pL\pN])(` + strings.Join(lists, "|") + `)(?:$|[^\pL\pN])`)
}

var (
	// One of ours, by how it's drawn,
	gameKindRe = gameWords(
		`pixel(?:[- ]?(?:art|kunst|games?|spiele?|gra(?:f|ph)ik|graphics|look|optik|stil|style))?|pixelated|pixelig\pL*|pixelisée?s?|pixelad[oa]s?|pixelat[oaie]|(?:of|in|with|aus|en|de|con|di|a) p[ií]xel(?:e?s|n)?`,
		`2[- ]?d|two[- ]dimensional|zweidimensional\pL*`)
	// by the time it's from,
	gameOldRe = gameWords(`(?:8|16|32|eight|sixteen)[- ]?bits?`, `retro(?:[- ]?(?:games?|spiele?|look|stil|style|gra(?:f|ph)ik))?|rétro|retrò|arcade(?:[- ]?(?:games?|spiele?))?`)

	// and by how it's played
	gameSideRe = gameWords(
		`side[- ]?scroll(?:ers?|ing|s)?|(?:horizontal(?:ly)?|sideways)[- ]scroll(?:er|ing|s)?|seitenscroller|(?:défilement|scrolling) (?:horizontal|latéral)|(?:scroll|desplazamiento) (?:lateral|horizontal)|scorrimento (?:laterale|orizzontale)`,
		`platform(?:ers?|ing|[- ]games?)|plattformer|plattformspiele?|plateformers?|plates?-?formes|jeux? de plate-?forme|plataformas|piattaforme`,
		`jump[- ]?(?:and|'?n'?|&|\+|und)[- ]?(?:run|shoot)s?|run[- ]?(?:and|'?n'?|&|\+)[- ]?gun`,
		`(?:endless|infinite|auto|automatic|side|pixel|2-?d)[- ]?runner|runner[- ]?(?:games?|spiele?)|(?:an?|einen?|un) runner|endlos-?runner|endlosläufer`,
		`(?:seen|viewed) from the side|side[- ]view|von der seite (?:gesehen|betrachtet)|seitenansicht|vue? de côté|vist[oa] de lado|vist[oa] di lato|vista lateral|visuale laterale`,
		`(?:from )?left to right|von links nach rechts|de gauche à droite|de izquierda a derecha|da sinistra a destra`)

	// a game, by its name: the one that's wanted (gameWished) or that's here (saidIn), and any
	gameNounRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:pixel|jump|video|retro|arcade)?-?(?:games?|platformer|shooter|side[- ]?scroller|jump[- ]?(?:and|'?n'?|&|und)[- ]?(?:run|shoot)|run[- ]?(?:and|'?n'?|&)[- ]?gun|spiele?|jeu|juego|gioco)(?:$|[^\pL])`)
	gameAnyRe  = gameWords(`\pL*games?|\pL*spiele?s?|jeux?|\pL*juegos?|\pL*gioc(?:o|hi)|\pL*shooters?`, `platformers?|plattformer|plateformers?|side[- ]?scrollers?|seitenscroller|(?:endless|infinite|auto|pixel)[- ]?runner|jump[- ]?(?:and|'?n'?|&|\+|und)[- ]?(?:run|shoot)s?|run[- ]?(?:and|'?n'?|&|\+)[- ]?gun`)

	// Another kind of game, whatever else the message says.
	gameElseRe = gameWords(
		// in 3D, or nearly
		`3[- ]?d|(?:three|3)[- ]dimensional|dreidimensional\pL*|tridimension\pL*|2[.,]5[- ]?(?:d|dimension\pL*|area|room|space|view|look|world|style|perspective)|voxels?|low[- ]?poly`,
		`three[-., ]{0,2}js|3js|web-?gl2?|web-?gpu|babylon[-. ]?js|a-frame|playcanvas|raycast(?:er|ing)|vr|virtual reality`,
		// through its own eyes, at a slant, from above
		`(?:first|1st|third|3rd)[- ]?person|fps|ego-?(?:shooter|perspektive|sicht)|ich-perspektive|(?:première|troisième) personne|(?:primera|tercera|prima|terza) persona|isom[eé]tri\pL*`,
		`top[- ]?down|twin[- ]?stick|bird'?s?[- ]?eyes?|overhead (?:view|camera|perspective)|(?:seen|viewed?|look(?:ing|s)?|shown|camera) (?:down )?from (?:above|overhead|the top)|vertical(?:ly)?[- ](?:scroll\pL*|shooters?)`,
		`von oben (?:gesehen|betrachtet)|(?:blick|sicht|ansicht|kamera|gesehen) von oben|vogelperspektive|draufsicht|vue? (?:du|de) dessus|vue? d'en haut|vist[oa] desde arriba|vista (?:cenital|aérea)|(?:vist[oa]|visuale) dall'alto`,
		// where one goes wherever one likes
		`open[- ]?world|offene[nrs]? welt(?:en)?|mondes? ouverts?|mundos? abiertos?|mond[oi] apert[oi]|free[- ]?roam\pL*|metroidvanias?|(?:move|walk|run|roam|explore|wander|drive|fly) (?:around )?freely|freely (?:move|walk|run|roam|explore|wander|drive)`,
		`no auto-?(?:run|running|scroll|scrolling)|(?:not|isn't) (?:an? |another |one of (?:the|those) )?(?:pixel |2d |auto-?|endless )*runners?|kein runner|pas un runner`,
		`frei (?:bewegen|(?:he)?rum\pL+|umher\pL+|erkund\pL+|begehbar\pL*)|überall (?:hingehen|hinlaufen|hinkommen)|(?:herum|umher|rum)(?:laufen|gehen|spazieren|wandern|fahren) (?:kann|kannst|können|könnte|darf|will)|(?:kann|kannst|können|könnte)(?: (?:man|ich|du|wir|dort|da|darin))* (?:herum|umher|rum)(?:laufen|gehen|spazieren|wandern|fahren)|mit (?:den )?(?:leuten|bewohnern|figuren|npcs?) (?:reden|sprechen)`,
		`(?:peux|peut|pouvoir|puisse|pouvez) (?:me|se|te|nous|vous) (?:promener|balader)|(?:je|tu) peux (?:marcher|aller|entrer) (?:dans|où|partout)|parler (?:aux|à des|avec (?:des|les)) (?:gens|habitants|personnages|pnj)|(?:promener|balader|déplacer|explorer|marcher) librement|(?:caminar|andar|pasear|mover(?:me|se|te)|explorar|recorrer(?:lo|la)?) libremente|(?:puedo|puede|puedas|pueda|poder) (?:pasear|dar vueltas)|(?:puedo|puedes|puedas) (?:caminar|andar|entrar) (?:por|a|en)|hablar con (?:la gente|personajes|npcs?|los habitantes)|(?:camminare|girare|muover(?:mi|si|ti)|esplorare|passeggiare) liberamente|(?:posso|può|puoi|possa|poter) (?:passeggiare|girare|andare in giro)|(?:posso|puoi) (?:camminare|entrare) (?:per|in|nell[ae]|nei)|parlare con (?:la gente|personaggi|gli abitanti)`,
		// a casino, cards, boards
		`casino[- ]?(?:type |style |themed )?(?:games?|spiele?|sims?|tycoon)|(?:jeux?|juegos?|gioc(?:o|hi))`+gameLooks+` (?:de |di |del |da )casin[oò]|gambling games?|jeux?`+gameLooks+` (?:de hasard|d'argent)|juegos?`+gameLooks+` de azar|gioc(?:o|hi) d'azzardo`,
		`(?:roulette|black ?jack|bingo|poker|slots?|slot machine|baccarat|craps|pachinko|chess|checkers|draughts|mah-?jongg?|domino(?:e?s)?|dice|memory|board|cards?|tabletop|trading card)[- ]?(?:games?|spiele?|tables?)`,
		`(?:play|plays|playing|spielt|spielen) (?:some |a |the |at )?(?:casino|slots?|roulette|black ?jack|bingo|poker|baccarat|craps|chess|checkers|cards|solitaire|schach|karten)|(?:jouer|joue) (?:à la|au|aux) (?:roulette|black ?jack|bingo|poker|échecs|cartes|dames)|(?:jugar|juega|juego) (?:a la|al|a las) (?:ruleta|black ?jack|bingo|póker|poker|ajedrez|cartas|damas)|(?:giocare|gioca) (?:alla|al|a|agli) (?:roulette|black ?jack|bingo|tombola|poker|scacchi|carte|dama)`,
		`deck[- ]?build\pL*|solitaire|solitär|jeux?`+gameLooks+` (?:de (?:cartes|société|plateau|dames|dés)|d'échecs)|juegos?`+gameLooks+` de (?:cartas|mesa|naipes|damas|dados|ajedrez|tablero)|gioc(?:o|hi)`+gameLooks+` (?:di carte|di dadi|da tavolo|degli scacchi|di scacchi|della dama)`,
		`\pL*(?:kasino|casino|glücks|karten|brett|würfel|gesellschafts|schach|memory|rätsel|denk|knobel|such|wort|quiz|renn|auto|sport|fußball|fussball|tennis|angel|strategie|aufbau|überlebens|bau|wirtschafts|schleich|kampf|prügel|rollen)spiele?`,
		// something to think about, or to read
		`puzzle[- ]?(?:games?|spiele?)|puzzlers?|match[- ]?(?:3|three)|escape[- ]?rooms?|hidden[- ]objects?[- ]games?|word (?:games?|search\pL*|puzzles?)|crosswords?|kreuzworträtsel|mots croisés|crucigramas?|cruciverba|rompecabezas|casse-?têtes?|rompicapo|sudokus?|minesweeper|tic[- ]?tac[- ]?toe|hangman|galgenmännchen|connect (?:four|4)|vier gewinnt|(?:quiz|trivia|typing)[- ]?(?:games?|shows?)|text[- ](?:based|adventures?)|textadventures?|interactive fiction|visual novels?|point[- ](?:and|&|n)[- ]click|dating sims?`,
		`jeux?`+gameLooks+` (?:de (?:réflexion|logique|mots|lettres|mémoire|quiz|rôles?)|d'énigmes|du pendu)|juegos?`+gameLooks+` de (?:lógica|ingenio|palabras|memoria|preguntas|rol)|gioc(?:o|hi)`+gameLooks+` (?:di (?:logica|parole|memoria|ruolo)|a quiz)`,
		// races and sports
		`(?:rac(?:e|ing|er)|driving|parking|sports?|football|soccer|basketball|baseball|tennis|golf|hockey|volleyball|cricket|rugby|bowling|boxing|wrestling|skat(?:e|ing)|skateboard(?:ing)?|snowboard(?:ing)?|ski(?:ing)?|billiards?|pool|darts?|fishing|surfing|olympics?)[- ]?(?:games?|sims?|manager)`,
		`(?:car|kart|street|horse|motorcycle|bike|boat|drag|truck|formula (?:1|one)|formel (?:1|eins)|f1)[- ]?rac(?:e|es|er|ers|ing)|racers?|formula (?:1|one)|formel (?:1|eins)|(?:auto|wett|pferde|kart|motorrad)rennen`,
		`jeux?`+gameLooks+` de (?:courses?|voitures?|sports?|foot(?:ball)?|tennis|basket|pêche)|courses? (?:de (?:voitures?|karts?|chevaux|motos)|automobiles?)|juegos?`+gameLooks+` de (?:carreras?|coches|autos|deportes?|fútbol|futbol|tenis|baloncesto|pesca)|carreras? de (?:coches|autos|karts?|caballos|motos)|gioc(?:o|hi)`+gameLooks+` di (?:corse?|macchine|auto|sport|calcio|tennis|basket|pesca)|corse? (?:di |d')(?:auto|macchine|kart|cavalli|moto)`,
		// building, running or planning something
		`strateg(?:y|ie)[- ]?(?:games?|spiele?)|real[- ]?time strategy|echtzeitstrategie\pL*|rts|4x[- ](?:games?|strategy)|tower[- ]?defen[cs]e|turmverteidigung|(?:city|base|town|colony)[- ]?build(?:er|ers|ing)|tycoons?|(?:life|city)[- ]?sims?|(?:management|business|shop|restaurant|hotel|hospital|zoo|farm|farming|god|cooking|pet|crafting|craft|survival|sandbox|stealth|idle|clicker|incremental|rhythm|music|dress-?up|colou?ring)[- ]?(?:games?|spiele?|sims?)|survival[- ]craft\pL*|\pL*simulators?|\pL*simulatoren|simulation games?|simulationsspiele?|tamagotchi\pL*|virtual pets?|clickers?|auto-?battlers?|battle royale|mobas?`,
		`(?:aufbau|wirtschafts|städtebau)simulation(?:en)?|bac à sable|jeux?`+gameLooks+` (?:de (?:stratégie|gestion|construction|survie|simulation|ferme|cuisine|rythme|combat|baston)|d'infiltration)|juegos?`+gameLooks+` de (?:estrategia|gestión|construcción|supervivencia|simulación|granja|cocina|ritmo|sigilo|lucha|peleas?)|gioc(?:o|hi)`+gameLooks+` di (?:strategia|gestione|costruzione|sopravvivenza|simulazione|fattoria|cucina|ritmo|lotta|combattimento)|gestional[ei]|picchiaduro`,
		// roles, and fights of one against one
		`(?:j|a|mmo)?rpgs?|mmos?|role[- ]?play(?:ing)?|dungeon[- ]crawl(?:er|ers|ing)|turn[- ]based|rundenbasiert\pL*|tour par tour|por turnos|a turni|fighting games?|beat[- ]?(?:'?em|them)[- ]?ups?|brawlers?`,
		`(?:snake|pong|breakout|asteroids|frogger|tetris|pac-?man)[- ]?(?:games?|clones?|spiele?)|(?:one|single)[- ]screen|pinball|flipperspiele?|2048[- ](?:games?|clone)|(?:like|game) 2048|plinko|whack-a-mole|simon says|claw machine|rock[-, ]+paper[-, ]+scissors|(?:i|you|u|we|one|players?)(?: (?:can|could|have to|must|get to))* (?:run|manage) (?:an?|my|your|the) (?:own )?(?:shop|store|farm|hotel|restaurant|casino|zoo|city|town|village|company|café|cafe|bakery|bar|factory|hospital)`,
		// several games at once
		`(?:two|three|four|five|six|seven|eight|nine|ten|\d+|several|multiple|zwei|drei|vier|fünf|sechs|mehrere|deux|trois|quatre|cinq|plusieurs|dos|tres|cuatro|cinco|varios|due|tre|quattro|cinque|diversi)(?: (?:pixel|art|small|little|tiny|different|new|simple|quick|short|fun|cool|retro|2-?d|8-bit|16-bit|arcade|platform|browser|html|kleine|neue|verschiedene|petits|pequeños|piccoli)){0,4} (?:games|spiele|jeux|juegos|giochi)`)

	// One for another program than a browser, and one for several people.
	gameElsewhereRe = gameWords(`pygame|godot|game ?maker|rpg ?maker|unity ?3d|unreal engine|phaser ?(?:3|\.?js)|pico-?8|roblox|c\+\+|c#|bevy|love2d`,
		`(?:in|with|using|mit|auf|en|avec|con|for|für|pour|para|per) (?:python|java|unity|unreal|swift|kotlin|lua|scratch|phaser|minecraft|excel|powerpoint)|(?:written|coded|programmed) in (?:rust|c|go|golang)|(?:python|java|rust|unity|excel) (?:games?|script|program|code|project)|(?:in|for) the terminal`)
	gamePlayersRe = gameWords(`multi-?player|mehrspieler\pL*|multijoueurs?|multijugador|multigiocatore|(?:two|2|three|3|four|4|several)[- ]players?|(?:zwei|2|drei|vier)[- ]spieler\pL*|(?:deux|2|trois|quatre) joueurs|(?:dos|2|tres|cuatro) jugadores|(?:due|2|tre|quattro) giocatori|co-op|coop (?:mode|game|play)|split[- ]?screen|pvp`)

	// Words that are another kind by themselves, as in "a game with roulette". Where the message says that it's seen from the side, or
	// counts its worlds and monsters, they may be a place or a thing in one of ours, and somebody is asked: "a platformer in a casino".
	gameMaybeRe = gameWords(
		`casinos?|kasinos?|casinò|slots|slot[- ]?machines?|roulette|ruleta|black ?jack|bingo|tombola|poker|póker|baccarat|craps|pachinko|gambling|spielautomat(?:en)?|einarmige[rn]? banditen?|machines? à sous|tragaperras|tragamonedas|lottery|lotto|lotería|lotterie`,
		`chess|schach|échecs|ajedrez|scacchi|checkers|backgammon|mah-?jongg?|playing cards|spielkarten|naipes|monopoly|scrabble|yahtzee|kniffel|puzzles?|riddles?|rätseln?|énigmes?|acertijos?|enigmi|tetris|sokoban|mazes?|labyrinths?|labyrinthes?|laberintos?|labirint[oi]|quiz(?:zes)?|trivia`,
		`racing|football|fußball|fussball|fútbol|futbol|calcio|soccer|basketball|baloncesto|baseball|béisbol|tennis|tenis|golf|hockey|volleyball|rugby|bowling|billiards?|billard|karts?`,
		`strategy|strategie|stratégie|estrategia|strategia|simulations?|simulación|simulazione|sandbox|survival|supervivencia|sopravvivenza|crafting|farming|stealth|cooking|rogue-?li[kt]es?|souls-?like|hack[- ]?(?:and|&|'?n'?)[- ]?slash|bullet[- ]?hell|shmups?|shoot[- ]?(?:'?em|them)[- ]?ups?|(?:space|arena) shooters?|mini-?(?:games?|spiele?|jeux?|juegos?)|minigiochi|(?:an|eine?|une?) escape[- ]?games?`,
		`(?:walk|run|wander|stroll|roam)(?:s|ing)? (?:around|about)|walk(?:ing)? (?:up |over )?to (?:different|various|each|every|any|other)|(?:herum|umher|rum)(?:zu)?(?:laufen|gehen|spazieren|wandern|läuft|geht)|(?:me|se|te|nous|vous) (?:promener|balader)|libremente|liberamente|librement`,
		`wasd|(?:with|using|mit|avec|con) (?:the |my |den |les |las |le )?(?:arrow keys|cursor keys|pfeiltasten|flèches|flechas|frecce|joystick)|npcs?`)

	// One walks about in these, or they're like a well-known game of another kind. Only where the message says that it's seen from the
	// side it may still be one of ours, and somebody is asked.
	gameApartRe = gameWords(
		`(?:i|you|u|we|one|players?|the hero)(?: (?:can|could|may|should|just|also|then|freely|get to|to|am able to|are able to|is able to))* (?:walk|run|move|go|wander|stroll|roam|drive|ride)(?: \pL+)? (?:around|about|anywhere|everywhere|wherever)|lets? (?:me|you|us|the player) (?:walk|wander|roam|stroll)`,
		`to (?:walk|wander|stroll) (?:around|about)|talk (?:to|with) (?:people|npcs?|villagers|townspeople|characters|everyone)|(?:enter|walk into|go into) (?:the |all |every |different )?(?:houses|buildings|shops|rooms)`,
		`zelda|pok[eé]mon|stardew|animal crossing|terraria|minecraft|vampire survivors|undertale|final fantasy|fortnite|call of duty|counter-?strike|gta|grand theft auto|skyrim|elden ring|dark souls|hollow knight|angry birds|candy crush|bejeweled|flappy bird|crossy road|bomberman|pac-?man|space invaders|galaga|arkanoid|street fighter|mortal kombat|tekken|smash bros|clash (?:of clans|royale)|age of empires|starcraft|warcraft|factorio|rimworld|sim ?city|the sims|balatro|slay the spire|hearthstone|mario ?kart|rocket league|(?:like|wie|comme|como|come) (?:doom|diablo|snake|pong|breakout|among us|hades|civilization|babylon)|(?:in|with|using) babylon|(?:doom|diablo|among us)[- ](?:like|style|clone)`)

	// Words that may be about another kind: the model that's asked knows more.
	gameDoubtRe = gameWords(`cards?|deck|dice|snake|pong|breakout|races?|idle|online|python|java|rust|scratch|unity|unreal|phaser|rennen|carreras?|course|cartes?|cartas|gara|craft`)

	// What only sounds like another kind, or like one of ours: a card shark, weapon slots, a race against time, zombies that walk around.
	gameSoundsRe = gameWords(
		`card[- ]?(?:sharks?|sharps?|dealers?|thie(?:f|ves)|soldiers?|tricks?)|(?:key|id|memory|punch|post|title|score|business|credit|graphics|sound|red|yellow)[- ]?cards?|houses? of cards`,
		`(?:\d+|one|two|three|four|five|six|eight|ten|more|extra|empty|free|weapons?|items?|inventory|saves?|skills?|gear|armou?r|equipment|power-?ups?|ammo|spells?|abilit(?:y|ies)|upgrades?|relics?|perks?|charms?|magic) slots?`,
		`from scratch|of course|obstacle courses?|\d+ ?(?:fps|hz)|fps (?:counter|display|drops?)|(?:high|stable|smooth|low|good) fps|(?:the )?first person (?:to|who|that)|(?:zum )?beispiele?n?|schauspiel\pL*|hörspiele?`,
		`(?:alien|human|ancient|elder|lost|evil|hostile|extinct|dying|elven|insect) races?|races? (?:of|against|through|past|across)|(?:idle|walk(?:ing)?|run(?:ning)?)[- ](?:animations?|poses?|frames?|cycles?|sprites?)`,
		`\pL+s (?:that|who|which)(?: \pL+)? (?:walk|run|wander|roam) (?:around|about)|(?:monsters|enemies|zombies|robots|guards|animals|villagers|aliens|creatures|ghosts|skeletons) (?:walk|run|wander|roam)(?:ing)? (?:around|about)`,
		`rpg[- ]?(?:elements?|elementen?|mechanics?|features?|stats|upgrades?|progression|levell?ing)|(?:role[- ]playing|puzzle|stealth|crafting|roguelike|roguelite|survival) elements?|rollenspiel-?elementen?|éléments? de (?:rpg|jeu de rôle)|elementos? (?:de )?rpg|elementi (?:da |di )?(?:rpg|gioco di ruolo)`,
		`(?:fight|fights|fighting|struggle|struggles|struggling|battle|battles|battling|chance|hope) (?:for|of) (?:(?:his|her|its|their|our) )?survival|(?:his|her|its|their) (?:own )?survival|(?:um|ums) (?:das |sein |ihr )?überleben|pour sa survie|por su supervivencia|per la (?:sua )?sopravvivenza`,
		`(?:in|inside|into|from|of|through) (?:an?|the|his|her) (?:\pL+ )?(?:simulation|sandbox)|(?:in|aus) eine[rm] (?:\pL+ )?simulation|dans une simulation|en una simulación|in una simulazione`,
		`chess[- ]?(?:pieces?|figures?|kings?|queens?|knights?|rooks?|pawns?)|schachfigur(?:en)?|(?:golf|tennis|bowling|soccer|billiard|hockey)[- ]?(?:balls?|clubs?|rackets?|sticks?|pucks?|pins?)|(?:foot|basket|base|volley)balls|baseball (?:bats?|caps?)|(?:football|soccer|basketball|baseball|hockey|tennis|golf|chess|poker) (?:players?|fans?|helmets?|champions?)|(?:fußball|fussball|tennis|schach|poker)spieler\pL*`,
		`(?:an?|one|the|eine[rnm]?|une?|una) (?:casino|kasino|football|racing|farming|chess|cooking) (?:world|level|stage|zone)|(?:casino|kasino|fußball|schach)-?welt|(?:monde|mundo|mondo) (?:du |del )?casin[oò]`,
		`(?:8|16|32)[- ]?bit[- ](?:music|sounds?|soundtracks?|audio|tunes?|musik|musique|música|musica)|\d{3,4} ?(?:x|×|by) ?\d{3,4} ?(?:pixels?|px)|\d{3,4} (?:pixels?|px)|(?:google )?pixel (?:\d+|phone|watch)|retro[- ]?futur\pL*|3-?d[- ](?:sounds?|audio|parallax)`)

	// words about a game, and not a game
	gameAskedRe = regexp.MustCompile(gameAskWords)
	gameAboutRe = regexp.MustCompile(gameAskWords +
		`|\b(?:ideas?|names|concept|design doc(?:ument)?|gdd|document|story|stories|poster|trailer|logo|cover|soundtrack|song|review|essay|article|blog|plot|script for|description|pitch|spreadsheet|table|list of|summary|sprites?|tilesets?|assets?|ideen|namen|konzept|geschichte|ask me|let's talk|don't (?:build|make|start)|frag mich)\b`)

	// a question is a wish only when somebody is asked to make it: "can you make me …?"
	gameQuestionRe = regexp.MustCompile(`[^.!?\n]*\?`)
	gamePoliteRe   = regexp.MustCompile(`(?i)^\W*(?:(?:hey|hi|hello|so|ok|okay|and|please)\W+)*(?:(?:can|could|would|will) (?:you|u|we)|kannst du|könntest du|würdest du|können sie|könnten sie|(?:tu )?(?:peux|pourrais)|(?:vous )?(?:pouvez|pourriez)|puedes|podrías|puoi|potresti)\b`)

	// what a "no" is said of ends with a comma or a "but", and stands close behind it: "not in 3D", "no puzzles, but a boss"
	gameNoEndRe   = regexp.MustCompile(`(?i)[,;:!?()\n]|[.](?:\s|$)|(?:^|[^\pL])(?:but|sondern|aber|mais|sino|pero|ma|bensì|(?:and|with) (?:an?|the|it|make|i|we)|(?:und|mit) (?:eine?[nmr]?)|(?:et|avec) une?|(?:y|con|ed?) una?)(?:$|[^\pL])`)
	gameNoRe      = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:no|not|never|without|dont|cannot|hate|avoid|instead of|rather than|anything but|other than|kein(?:e[nmrs]?)?|nicht|nie|niemals|ohne|(?:an)?statt|pas|sans|jamais|aucune?|au lieu d\w*|plutôt que|ni|sin|nunca|en (?:vez|lugar) de|non|senza|nessun[oa]?|invece d\w+)(?:$|[^\pL])|n't(?:$|[^\pL])`)
	gameNotOnlyRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:not|nicht|pas|no|non)(?: (?:too|so|that|very|just|only|really|zu|sehr|nur|bloß|trop|très|seulement|juste|muy|demasiado|solo|sólo|solamente|troppo|molto|soltanto))+(?:$|[^\pL])`)

	// One game that's to be made: who has it made, or "a …" at the message's beginning, then what it's like, and its name. Between the two
	// stands nothing that makes it something about a game, or one that's there: "a poster for a game", "make the game harder".
	gameMakeRe = gameWords(`make|build|create|code|program|write|design|develop|generate|give (?:me|us)|i need|we need|want|wanna|(?:i'd|we'd|would)(?: really| also)? (?:like|love)|can i (?:have|get)`,
		`macht?|mache|baut?|baue|bastle|bastel|erstellt?|erstelle|programmiert?|programmiere|entwickelt?|entwickle|schreibt?|schreibe|gib mir|brauche|will|wollen|möchten?|hätten?|wünsche|(?:kannst|könntest|würdest) du|(?:können|könnten|würden) sie`,
		`fais|faites|faire|crée|créer|créez|programmer?|développe|construis|écris|génère|donne-moi|veux|voudrais|aimerais|il me faut`,
		`haz|hazme|haga|hacer|hacerme|crea|créame|crear|crearme|construye|programa|desarrolla|genera|escribe|dame|quiero|quisiera|necesito`,
		`fai|fammi|fare|farmi|creami|creare|crearmi|costruisci|programma|sviluppa|scrivi|dammi|voglio|vorrei|mi serve`)
	gameBeginsRe = regexp.MustCompile(`(?i)^\W*(?:(?:hey|hi|hello|hallo|ok|okay|so|and|now|next|please|also|bitte|jetzt|nun|und|salut|bonjour|et|maintenant|hola|ahora|ciao|ora|adesso)\W+)*(?:an?|another|one|eine?|noch eins?|une?|una|uno)\s`)
	gameOneRe    = gameWords(`(?:\pL+-)*\pL*(?:game|spiel|juego|gioco)|jeu`, `\pL*shooter|platformer|plattformer|plateformer|side-?scroller|(?:endless|infinite|auto)[- ]?runner|jump[- ]?(?:and|'?n'?|&|und)[- ]?run|run[- ]?(?:and|'?n'?|&)[- ]?gun`,
		`(?:j|a|mmo)?rpg|fps|rogue-?li[kt]e|metroidvania|text[- ]?adventure|tower[- ]?defen[cs]e|city[- ]?builder|tycoon|clicker|racer|dungeon[- ]crawler|beat[- ]?(?:'?em|them)[- ]?up|shoot[- ]?(?:'?em|them)[- ]?up|bullet[- ]?hell|battle royale|visual novel|(?:flight|driving|farming) simulator|tetris|pac-?man|pong|sudoku|minesweeper|solitaire|space invaders`)
	gameNextRe   = regexp.MustCompile(`^[ '-]+(\pL+)`)
	gameEndRe    = regexp.MustCompile(`[.!?;](?:\s|$)|\n`) // of a sentence, and not in three.js
	gameNotNewRe = gameWords(`about|for|of|on|to|from|with|in|into|like|as|that|which|who|where|when|if|my|your|our|his|her|their|the|this|these|those|or|is|are|was|each|every|play|plays|playing`,
		`über|für|von|vom|zu|zum|zur|mit|im|aus|auf|wie|das|dem|den|die|der|dass|wo|wer|wenn|meine?[nmrs]?|unsere?[nmrs]?|jede[nmrs]?|oder|spielen`, `sur|pour|de|du|des|avec|dans|à|au|aux|le|les|mon|ma|mes|notre|ce|cette|qui|que|où|comme|chaque|jouer`,
		`sobre|para|del|con|en|el|los|las|mis?|como|donde|cada|jugar`, `sul?|per|di|della?|il|lo|gli|mi[oa]|che|come|dove|ogni|giocare`)
)

var (
	// gameSeveralRe is several things that are asked for, right behind the word that asks for them, and what they are: "20 different ads",
	// "a list of presents". A game that's named besides is one of them, and gameListRe has it named in the same breath: "20 ads: a board
	// game, a kite …".
	gameSeveralRe = regexp.MustCompile(`(?i)^(?:[^\pL\pN]+(?:me|us|up|a|an|the|my|about|at least|exactly|just|mir|uns|eine?|etwa|genau|moi|nous|une?|environ|una|unos|unas|circa))*[^\pL\pN]+` + gameSeveral + `[^\pL\pN]+(\pL+)`)
	gameListRe    = regexp.MustCompile(`(?i)^[^,:;(–—]*(?:[,:;(–—]|$)`)
	// gameToldRe goes on to say something of a game: "a board game has to be among them". gameMadeRe says that it's to be made all the same, and
	// gameLikedRe is somebody who'd like to have it: "a racing game would be great for my son".
	gameToldRe  = regexp.MustCompile(`(?i)^\s+(?:too |also |auch |aussi |también |anche )?(?:has|have|needs?|must|should|is|are|was|belongs?|comes?|goes|counts?|(?:would|could|can|may|might) be|muss|soll(?:te)?|ist|gehört|darf|kommt|doit|devrait|est|tiene|debe|debería|es|está|deve|dovrebbe|è|va)(?:$|[^\pL])`)
	gameMadeRe  = regexp.MustCompile(`(?i)^[^.!?;\n]*\b(?:made|built|created|programmed|coded|developed|designed|gemacht|gebaut|programmiert)\b`)
	gameLikedRe = regexp.MustCompile(`(?i)^\s+(?:would|could|might) be (?:(?:an?|the|so|such|really|very|just|pretty|super|absolutely|quite) )*(?:great|good|nice|cool|fun|awesome|amazing|lovely|perfect|ideal|fantastic|wonderful|brilliant|neat|fine|better|enough|welcome|lot of fun)\b`)
	// Some words for several also stand before a single thing (gameLooseRe): "some action", "some cool, scary zombie game". Then there has to be
	// more than one of it close behind (gameManyRe): "some ads", "many different presents".
	gameLooseRe = regexp.MustCompile(`(?i)[^\pL\pN](?:some|many|different|various)[^\pL\pN]+\pL+$`)
	gameManyRe  = regexp.MustCompile(`(?i)[^\pL\pN](?:some|many|different|various)(?: [\pL'-]+){0,2} [\pL'-]*[^\PLs]s(?:$|[^\pL])`)
)

const gameSeveral = `(?:\d{1,3}|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|fifteen|twenty|thirty|forty|fifty|(?:a )?(?:hundred|dozen)|several|many|some|different|various|lists?|sets?|series|collection|pile` +
	`|zwei|drei|vier|fünf|sechs|sieben|acht|neun|zehn|zwölf|zwanzig|dreißig|mehrere|viele|einige|verschiedene|liste` +
	`|deux|trois|quatre|cinq|dix|vingt|trente|plusieurs|quelques|dos|tres|cuatro|cinco|diez|veinte|treinta|varios|varias|lista|due|tre|quattro|cinque|dieci|venti|trenta|vari|varie|alcuni|alcune)`

// gameOwnCounts are what a game itself has so many of: "a 16 bit, side-scrolling shooter".
var gameOwnCounts = gameWordSet("bit bits player players person persons people minute minutes level levels world worlds stage stages lane lanes wave waves car cars map maps spieler minuten welten joueurs niveaux mondes jugadores niveles mundos giocatori livelli mondi")

// gameSeveralAsked is whether what's said behind a word that asks for something has several things asked for, no counts of a game's own.
func gameSeveralAsked(behind string) bool {
	m := gameSeveralRe.FindStringSubmatch(behind)
	return m != nil && !gameOwnCounts[strings.ToLower(m[1])] && (!gameLooseRe.MatchString(m[0]) || gameManyRe.MatchString(behind))
}

// gameAskWords is how a question begins.
const gameAskWords = `(?i)^\W*(?:how|what|why|which|when|where|who|whose|is|are|was|were|do|does|did|should|has|have|explain|tell|compare|summari[sz]e|translate|review|list|name|wie|was|warum|welche[rs]?|wann|wo|wer|ist|sind|erkläre?|comment|pourquoi|quel(?:le)?s?|est-ce|cómo|por qué|cuál|qué|come|perché|quale)\b`

// These are why one computer makes a game, for the line under it.
const (
	gameAloneKind    = "Hydra only shares out pixel games that run from left to right, so one computer makes this one"
	gameAloneWhere   = "Hydra only shares out games that are played in the browser, so one computer makes this one"
	gameAlonePlayers = "Hydra only shares out games for one player, so one computer makes this one"
)

// gameSays goes through what a pattern finds in a message. yes: it's said; no: it's ruled out, as in "not in 3D" or "no puzzles".
func gameSays(re *regexp.Regexp, s string) (yes, no bool) {
	for from := 0; ; {
		at := re.FindStringSubmatchIndex(s[from:])
		if at == nil {
			return yes, no
		}
		if gameRuledOut(s[:from+at[2]]) {
			no = true
		} else {
			yes = true
		}
		from += at[3] // the sign behind it may stand before the next one
	}
}

// gameRuledOut is whether a "no" is said of what comes next, by the words before it.
func gameRuledOut(before string) bool {
	if ends := gameNoEndRe.FindAllStringIndex(before, -1); len(ends) > 0 {
		before = before[ends[len(ends)-1][1]:]
	}
	near := strings.Fields(gameNotOnlyRe.ReplaceAllString(before, " "))
	return gameNoRe.MatchString(strings.Join(near[max(0, len(near)-6):], " "))
}

// gameSaidIn is a message in small letters, without what only sounds like a kind of game. A long one says what it wants at its
// beginning or at its end.
func gameSaidIn(message string) string {
	return gameWithout(gameSoundsRe, strings.ReplaceAll(strings.ToLower(middleOut(message, 3000, 1000)), "’", "'"))
}

// gameWithout is a message without what a pattern finds in it. The signs around that stay.
func gameWithout(re *regexp.Regexp, s string) string {
	var b strings.Builder
	for {
		at := re.FindStringSubmatchIndex(s)
		if at == nil {
			return b.String() + s
		}
		b.WriteString(s[:at[2]])
		s = s[at[3]:]
	}
}

// gameSort is what a message says of the kind of game it wants.
type gameSort struct {
	ours  bool // it names one of ours, and rules nothing of that out. All else is only looked at then
	side  bool // it says that it's seen from the side
	aGame bool // it speaks of a game, and not of a picture

	other       bool // it names another kind,
	where, many bool // another program than a browser, or several players
	apart       bool // one walks about in it, or it's to be like a well-known game of another kind,
	maybe       bool // or it has a word that's another kind by itself, and may be only a place in one of ours
	counted     bool // it counts the worlds, monsters, weapons or bosses, two of these at least
}

func gameSortOf(message string) (k gameSort) {
	s := gameSaidIn(message)
	look, notLook := gameSays(gameKindRe, s)
	side, notSide := gameSays(gameSideRe, s)
	old, _ := gameSays(gameOldRe, s) // (16 bits and not 8 is one of ours)
	if k.ours, k.side = (look || side || old) && !notLook && !notSide, side; !k.ours {
		return k
	}
	k.other, _ = gameSays(gameElseRe, s)
	k.where, _ = gameSays(gameElsewhereRe, s)
	k.many, _ = gameSays(gamePlayersRe, s)
	k.maybe, _ = gameSays(gameMaybeRe, s)
	k.apart, _ = gameSays(gameApartRe, s)
	asks := readAsks(middleOut(message, 3000, 1000), false)
	k.counted = asks.numbered() > 1
	k.aGame = gameAnyRe.MatchString(s) || len(asks.n)+len(asks.each) > 1
	return k
}

// sideGameAsked is whether a message itself asks for a game of the one kind that all computers can make together, and names no
// other: a pixel game, one in 2D or in 8 bits, a platformer, a jump and run. Only then a model may pick that way.
func sideGameAsked(message string) bool { return gameSortOf(message).sideGame() }

func (k gameSort) sideGame() bool {
	return k.ours && k.aGame && !k.where && !k.many && !k.another()
}

// another is whether it's of another kind, by all it says.
func (k gameSort) another() bool {
	return k.other || !k.side && (k.apart || k.maybe && !k.counted)
}

// gameAlone is why one computer makes the game that a message asks for, "" when it asks for none or for one of ours.
func gameAlone(message string) string {
	if !wantsGame(message) {
		return ""
	}
	switch k := gameSortOf(message); {
	case k.sideGame():
		return ""
	case !k.ours || k.another():
		return gameAloneKind
	case k.where:
		return gameAloneWhere
	case k.many:
		return gameAlonePlayers
	}
	return gameAloneKind
}

// wantsGame is whether a message asks for a game to be made, of whatever kind: "make me a zombie game in threejs", "kannst du mir ein
// Rennspiel bauen?". Not a question about one, nor what's for one, nor a change to one that's there.
func wantsGame(message string) bool {
	s := gameSaidIn(message)
	if gameAskedRe.MatchString(s) || slices.ContainsFunc(gameQuestionRe.FindAllString(s, -1), gameAskedRe.MatchString) {
		return false
	}
	for from := 0; ; {
		at := gameOneRe.FindStringSubmatchIndex(s[from:])
		if at == nil {
			return false
		}
		before, behind, earlier := s[:from+at[2]], s[from+at[3]:], ""
		from += at[3]
		if ends := gameEndRe.FindAllStringIndex(before, -1); len(ends) > 0 {
			earlier, before = before[:ends[len(ends)-1][1]], before[ends[len(ends)-1][1]:]
		}
		if next := gameNextRe.FindStringSubmatch(behind); next != nil && (gameHalves[next[1]] || gameHalvesToo[next[1]]) {
			continue // a game night
		}
		between := ""
		if made := gameMakeRe.FindAllStringSubmatchIndex(before, -1); len(made) > 0 {
			between = before[made[len(made)-1][3]:]
			if head := gameListRe.FindString(between); len(head) < len(between) && gameSeveralAsked(head) {
				continue // "write 20 ads: a board game, a kite …"
			}
		} else if begins := gameBeginsRe.FindStringIndex(before); begins != nil {
			liked := gameLikedRe.MatchString(behind) && !wantsTelling(earlier) // ("Suggest some gifts. A video game would be fine.")
			if gameToldRe.MatchString(behind) && !gameMadeRe.MatchString(behind) && !liked || gameOneOfThem(earlier) {
				continue // "Write 20 different ads. A board game has to be among them."
			}
			between = before[begins[1]-1:]
		} else {
			continue
		}
		if len(strings.Fields(between)) < 12 && !gameNotNewRe.MatchString(between) {
			return true
		}
	}
}

// gameOneOfThem is whether what's said before asks for several things, one of which a game may be then.
func gameOneOfThem(earlier string) bool {
	for _, at := range gameMakeRe.FindAllStringSubmatchIndex(earlier, -1) {
		if gameSeveralAsked(earlier[at[3]:]) {
			return true
		}
	}
	return false
}

// gameAskers are the words that may stand before the game's name when it's the game that's wanted: who wants it, and what it's
// like. "Make a landing page for my pixel game" and "homework: in a pixel game" have others.
var gameAskers = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a an another one new next big small little large huge giant tiny long short cool nice fun funny great good real complete whole full detailed rich deep colorful colourful beautiful pretty cute scary dark classic old school fashioned styled action adventure
 pixel pixelated art style look 2d 8 16 8bit 16bit bit retro arcade platform side scrolling scroller jump run n gun shoot spiel grafik stil
 hey hi hello ok okay so well and now then please pls plz thanks thank just maybe really let's lets can could would will you u we we'd we'll i i'd i'll us me want wanna need like love to have make makes build create write code program design develop give do it
 ein eine einen großes grosses kleines neues schönes cooles tolles lustiges buntes und jetzt noch mal hallo ich wir du mir uns möchte möchten will wollen hätte hätten gern gerne brauche bitte kannst könntest mach mache macht bau baue bastel bastle programmier programmiere erstell erstelle entwickle schreib
 un une grand petit nouveau joli beau bon salut bonjour et maintenant je j'aimerais on nous moi voudrais veux aimerais s'il te vous plaît peux pourrais fais fait faire crée créer
 una gran grande pequeño nuevo hola y ahora yo quiero quisiera necesito me nos puedes podrías por favor haz hazme crea créame hacer
 uno piccolo nuovo bel ciao e adesso ora voglio vorrei mi ci puoi potresti per favore fai fammi creami creare fare`) {
		m[w] = true
	}
	return m
}()

// gameHalves make the word "game" the first half of another one: a game design isn't a game.
var gameHalves = gameWordSet("s design designer dev developer developers development studio studios night nights plan planner idea ideas jam engine engines show store website webpage site page landing trailer tester title manual guide wiki menu club magazine blog event party boy map maps character characters level levels webseite seite abend entwickler")

// gameHalvesToo are more of them, for where they stand right behind it: "a game texture", and not "a game. Music by …".
var gameHalvesToo = gameWordSet("texture textures asset assets sprite sprites model models prop props icon icons art artwork sound sounds music review reviews rule rules recommendation recommendations report recap theory controller pad console day room tips")

func gameWordSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}

// meansGame is whether a message asks for a new game of this kind so clearly that a program can say so: it names a pixel or
// 2D game and no other kind, and at least two of worlds, monsters, weapons and bosses by a number above one.
func meansGame(message string) bool {
	if len(message) > 4000 || !gameNounRe.MatchString(message) || gameAboutRe.MatchString(message) || !gameWished(message) {
		return false
	}
	k := gameSortOf(message)
	return k.sideGame() && k.counted && !k.apart && !k.maybe && !gameDoubtRe.MatchString(gameSaidIn(message))
}

// gameWished is whether the game itself is what's wanted, and not something about one: before its name there's nothing but who
// wants it and what it's like, and nothing is asked about it.
func gameWished(message string) bool {
	s := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(message), "’", "'"), "2-d", "2d")
	at := gameNounRe.FindStringIndex(s)
	if at == nil || slices.ContainsFunc(gameQuestionRe.FindAllString(s, -1), func(q string) bool { return !gamePoliteRe.MatchString(q) }) {
		return false
	}
	words := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' })
	}
	if behind := words(s[at[1]:]); len(behind) > 0 && gameHalves[strings.Trim(behind[0], "'")] {
		return false
	}
	return !slices.ContainsFunc(words(s[:at[0]]), func(w string) bool { return !gameAskers[strings.Trim(w, "'")] })
}

// numbered is of how many kinds it wants more than one, by a number.
func (a gameAsks) numbered() (n int) {
	for _, what := range []string{"worlds", "monsters", "weapons", "bosses"} {
		if a.n[what] > 1 || a.each[what] > 0 && a.n["worlds"] > 1 {
			n++
		}
	}
	return n
}

// gameMeant is the way for a pixel game when the message clearly means one, nil when somebody has to be asked. In a chat that
// has one it may be more for it that's meant; only a clear change to what's in it is known here (hydra_game_change.go). Behind
// another reply "make it a bit easier" is about that one.
func (l *hydraLead) gameMeant(s *Session) (*hydraWay, string) {
	if len(gamesOfChat(s)) > 0 {
		if g, err := readGame(gameOfChat(s, l.goal)); err == nil && changesGame(l.goal, g.plan) && (g.plan.saidIn(l.goal) || gameWasLast(s)) {
			return hydraChangeGameWay(s), "It's a change to the game that's here, so only that is made anew."
		}
		return nil, ""
	}
	if !meansGame(l.goal) {
		return nil, ""
	}
	for _, w := range l.hydraWays(s) {
		if w.id == "game" {
			worlds := ""
			if n := readAsks(l.goal, false).n["worlds"]; n > 1 {
				worlds = fmt.Sprintf(" with %s worlds", numberWord(n))
			}
			return w, "It's a game" + worlds + " whose parts are made one by one, so all your computers take part."
		}
	}
	return nil, ""
}

// gameWasLast is whether the last reply before this message was the chat's game, or something done to it. The message, and its
// own reply that's still empty, are the last two.
func gameWasLast(s *Session) bool {
	for i := len(s.Messages) - 3; i >= 0; i-- {
		if m := &s.Messages[i]; m.Role == "assistant" {
			return m.LongRun != nil && (m.LongRun.Kind == "hydra-game" || m.LongRun.Kind == "hydra-more" || m.LongRun.Kind == "hydra-change")
		}
	}
	return false
}
