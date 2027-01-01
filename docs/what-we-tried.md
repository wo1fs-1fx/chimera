# What we've tried

Most nights Chimera gets something to do on five computers that one person owns. This page keeps what came of it, above all what went wrong, so you can skip our dead ends.

[The short version](#the-short-version) · [One model, or a team?](#one-model-or-a-team) · [The models](#the-models) · [Making things](#making-things) · [Checking the work](#checking-the-work) · [Speed and memory](#speed-and-memory) · [Mistakes, and what fixed them](#mistakes-and-what-fixed-them) · [Every test, by date](#every-test-by-date)

**How to read it**

- Every number was measured. Most tests ran once, so a point or a few minutes may be chance.
- The judges who gave points are AI models (Claude). They saw the results side by side and didn't know who had made which. Where it says "a person", a person looked, without names too.
- **Yes** means it works and we use it; where Chimera can't do it by itself yet, the row says so. **Sort of** means it helps in some cases, or costs about what it gives. **No** means we stopped.
- Last updated on January 1, 2027, with Chimera 1.6.4. By December 27 it was 4,413 test chats with 5,828 replies. Where a mistake has a fix, that version has it, unless it says otherwise.

| What we call it | What it is |
|---|---|
| Mac Studio | M3 Ultra, 96 GB of memory |
| Big MacBook | M4 Max, 36 GB |
| Small MacBook | M4 Pro, 24 GB |
| Gaming laptop | RTX 3080 Ti with 16 GB, and 32 GB beside it, on Linux |
| iMac Pro | From 2017: Radeon Vega 56 with 8 GB, and 32 GB beside it, on Linux |

## The short version

1. **Start with one good model that can see its own work.** On games and websites no team has beaten it when it had the same kind of pictures to work with.
2. **Give the other computers jobs of their own:** pictures, 3D models, research, a second reading, or their share of a pile of equal pieces. Not whole pages, and not opinions on things they can't see.
3. **Cut a big 3D scene into parts that a program can join.** Built that way, scenes got four or five stars of five from a person, and the same ones written as a single page one to four. The one we had built both ways, one computer did as well as five, only slower.
4. **Run what a model makes before you judge it,** and tell it the exact line that broke.
5. **Have facts checked one at a time,** each with its source beside it.
6. **Time your computers.** The biggest model is rarely the quickest, and the speeds they list are often wrong.
7. **When it has to be right, have a program check it, and ask twice.** Small slips go back at once, and where two answers differ, a third decides. Of 96 mails 95 came out right that way. One answer each got 85 to 93.

## One model, or a team?

| What we tried | Works? | What happened |
|---|---|---|
| One strong model alone, looking at its own screenshots | **Yes** | On the first night Qwen 3.8 Flash Next alone beat every team on all three tasks. A 3D walk got 7.5 points of 10, against 4.5 and 3.0. A small game got 7.0 against 4.5, a website 7.0 against 6.0. It opened its own pages up to 21 times in a run and fixed what it saw. |
| Other computers making pictures and 3D models meanwhile | **Yes** | Six 3D models took 12½ minutes on three Macs. Eight took 4½ with the gaming laptop's help. Meanwhile the lead goes on writing. |
| The same prompt for one computer alone and for all five, picked by a person who didn't know which was which | **Yes**, for one | Eleven prompts: two websites, four 3D worlds, three games, two jobs in writing. Qwen 4 35B at 8 bits on the Mac Studio, working step by step with its tools, against the same model in smaller versions on all five, led by our script. The person took the Mac Studio's eight times and the five's once, and saw no difference in the writing. It wasn't a fair fight, though: our rules forbade the five painted pictures and maps, which the Mac Studio had in five of its eight wins, and hardly any of their models got to see its own work. Alone, the model opened its nine pages 50 times to look at them and made over 100 changes. |
| A place with a game at every table, one computer for each game | **Yes**, so far | The one pair that the five won: a pixel casino to walk around in, with eight games. A script of ours had the hall, the walking and the chips ready. Played through, only two of the eight games worked properly, though our robot had called all of them fine. At craps nobody could win, and red and black never paid at roulette. |
| One computer doing all of it | **Yes** | The Mac Studio wrote a website and painted its 8 pictures in 32 minutes, for 8.5 points. With two more computers painting, the best one took 41 minutes and got 7.5. |
| One quick model for a pile of small jobs | **Yes** | 96 made-up customer mails, to answer by a shop's rules. Qwen 4 35B alone worked through all of them in one go, in 11.1 minutes, and got 94 entirely right. A 125B model alone took 17.1 and got 84. |
| Helpers doing the same job too, to be sure | **Yes** | The 125B model answered the 96 mails itself while two other computers did so as well, and then compared. All 96 were right, in 22.6 minutes. |
| A second reader | **Yes** | Another computer reads a finished site for words that don't agree, or a game's code for mistakes. It found 16 slips on four sites, and 9 and 7 faults in two games. We checked each one, and all were real. |
| Critics that see, testers that play | **Yes** | Shown a PDF, a 9B model found all 4 faults we had planted, in 8 seconds. Another helper played a small game 20 times and found all 5 planted in it. |
| A pile of equal pieces, shared by five computers | **Yes** | Qwen 4 35B on each, at 4 bits or 3. The 96 mails took 3.3 minutes, against 9.8 on the Mac Studio alone, and were just as good. 24 small shops for a street in 3D took 18 minutes, against 48 on the big MacBook alone. A person gave both streets five stars, and one star to the same street written as a single page. Of 24 tiny games the five had 23 after 27 minutes, where the quickest of them alone had 9. Whoever is free takes the next piece. At the end a quick computer also does what a slow one is still at, and the first answer counts. A script of ours handed the pieces out. Since 1.4.8 Chimera does that itself when a long task is a pile. |
| Two answers that have to agree | **Yes** | Each piece by two computers, with a third where they differ. Half to two thirds of the mistakes went away. One answer each got 85 to 93 of the 96 mails right, in eleven rounds. Two that agree got 92, in 7.1 minutes. With a program that checked every reply first it was 95, in 6.8. Of sixty puzzles it was 58, where one answer got 54 to 56. This was our script, too. |
| Several tries of the same thing, then a pick | **Yes** | Sixteen small programs with many odd cases, by the same model on five computers. A single try got 8.8 right on average, 4 to 12 by computer. What most of five tries agree on got 13.3. The version that passes the most examples, written by the others from the same description, got 14. With three tries it was 10.9 and 12.9. It took about two and a half times as long as one computer alone, again with our script. |
| One moving picture, built by five computers | **Yes** | Three scenes from Greek myths, one prompt and two pictures each: a ferryman in a flooded hall, Medusa's garden, stone Titans in a desert. Three computers first made fifteen 3D models. Each scene was cut into five parts with their places in metres, by us and not by the model, and every part was built at least twice, by different computers. Then came fourteen tries at light and camera, and models that see picked. All three took 78 minutes, our repairs on the way among them. A person who saw no names gave them 4, 4 and 5 stars of 5. The same model alone got 3, 2 and 3 in 20 minutes a scene, and 3, 2 and 4 with the finished 3D models in its folder. And a program had to see what no maker could, that the rocks of one hid the cave of another. |
| Five critics for one film, and only what two of them name gets mended | **Sort of** | Two scenes in 3D that Qwen 4 35B had planned itself, from one sentence each, and that five computers had built in parts. Five looks at eight moments of the film, each by itself, then it goes round again. They do find real faults: about 22 notes a round, and three to eight faults that two of them share. Mending is the hard part. Of 43 repairs in thirteen rounds, 13 made the film better. By the stars of a person who saw no names, the weaker scene went from 2 to 3, and the better one had 4 before and after. |
| Finding the line behind a fault first | **Yes** | The critics see what's wrong and guess wrongly whose work it is. So the film stands still, and a program takes out what one line of code has put there, one line after the other, and measures the spot they point at. That takes a second and a half for a moment. One line of fog, by whoever built the lantern bearer, made over 90 % of a glaring bank that critics had blamed on the light and on the stag. Three builders had been mending the wrong thing. With the line and a picture without it, 10 of 28 repairs were kept, against 3 of 15 before. |
| One model in two roles | **Yes** | The model that wrote a page or a script then writes tests for it, and Chimera runs them. Five pages with a planted fault each were right again in about a minute. Four scripts went from 19 failed tests to 3. |
| Small models taking turns, against one reply by a big one | **Sort of** | Two scenes in 3D, from one sentence each. Qwen 4 35B on up to four computers took turns: a plan, 3D models, parts, light, and one round of critics. Flash Next, 125B, wrote all of it in one reply on the Mac Studio, and nobody went over it. By the stars of a person who saw no names, the turns won both, 4 to 3 and 3 to 2. A third scene had got 3 by turns the evening before, and the big model's version got 2. Two of its three films came out very dark, which it never got to see. But the turns wrote seven times as much, about 220,000 tokens against 33,000. |
| A smaller model in the lead | **Sort of** | On websites Qwen 4 35B keeps up and is quicker: 16 to 23 minutes, against 28 to 34 for the 125B model. Its 3D game came last of four. |
| Examples by others, then one more pair of eyes | **Sort of** | The same sixteen programs, one try each. Where it didn't agree with the examples of two other computers, a third worked out who was right and mended it: 11.6 right instead of 8.8. Three tries and a pick cost about as much and got more. |
| A long task split over three computers | **Sort of** | The 96 mails took 16.6 minutes that way, against 11.1 on the quickest computer alone. The last step writes every answer out once more, and the other two computers are three to four times slower. |
| A plan first, then pieces for a helper | **Sort of** | Six everyday jobs, done twice by Qwen 4 35B on the Mac Studio. With a plan that hands pieces to the gaming laptop, all six came out right, though two of them only after we had changed the lead's rules. By itself it got three. But the splitting won none of them, and small jobs took two to seven times as long. What helped was the laptop's picture tool and its other models, which the model by itself couldn't reach, and a second look: the laptop had put cumin for caraway in a recipe, and the lead found it on reading the text again. By itself the lead made the same slip and never looked. |
| A free hand: the lead decides who does what | **Sort of** | The first night's website came out fuller but less polished, 6.0 against 7.0. The next night's got 4.75. |
| A relay: one model designs, another builds, the first goes over it | **Sort of** | It tied for first at 8.5 points, but ran into its 75-minute limit. One model with the same kind of pictures took 32. |
| Handing a finished piece on, to make it prettier | **No** | 22 tiny games were made over by another computer. Shown both versions in both orders, models that see preferred five of the new ones and five of the old ones. For the other twelve they couldn't tell. |
| Critics that only get words | **No** | They judged how a page looks from its code. One suggestion put static noise over the whole picture. Every team with such critics lost to the model alone. |
| Every computer writes the whole page, and votes pick the best | **No** | Seven prompts. A person saw the page that was picked beside one the Mac Studio had made alone, and took the other one all seven times. Of everything the five wrote, 14 % was in the pages that were shown. Half of the votes were asked wrongly, too (see "Two pictures the wrong way round" below). |
| Helpers writing whole pages | **No** | 4.5 and 5.5 points, each below the model alone. A page is only three to four times as long as the brief it needs, so a quick lead saves two or three minutes and loses them again checking. |
| Waiting for helpers | **No** | More than a third of the teams' time went on it, and over half in one run. All three runs with critics hit the 100-minute limit. Alone, the model took 21 to 47. |

## The models

Speeds are tokens a second, as measured on that computer. A token is about three quarters of a word.

| Model | Where, and how fast | What it did here | Works? |
|---|---|---|---|
| **Qwen 4 35B** | Mac Studio 68 to 70 at 8 bits, 74 to 91 at 4. Big MacBook 82 to 87, small MacBook 78 at 3 bits, gaming laptop 22 to 34, iMac Pro 18 to 22 | Our everyday model: piles of small jobs, websites, checking facts. A person who didn't know who had made what gave its 3D scenes the most stars of seven models. It makes slips in big 3D games. (Ours is a community finetune of it.) | **Yes** |
| **Qwen 3.8 Flash Next**, 125B | Mac Studio 32 to 38 from the SSD, 48 whole in memory. Gaming laptop 8 to 17, iMac Pro 8 | Leads long jobs and reads chats of 500,000 tokens. Without thinking it got lost repairing 3D scenes. | **Yes** |
| **Hy4.1 Flash**, 220B at 3 bits | Mac Studio 19 | Better than Flash Next in all six 3D scenes, in half the time. It looks at its page three or four times, mends two or three things and stops. | **Yes** |
| **Qwen 3.8 27B** | Mac Studio 85 | Pages from templates, where 68 of 73 ran the first time, and judging pictures. | **Yes** |
| **Gemma 4 26B** | iMac Pro 31 | The best pick on an 8 GB card: 20 of 20 questions, 44 of 47 code checks. It's twice the card's size and still twice as fast as the 9B models there. | **Yes** |
| **Flint 1.1 40B** | iMac Pro 21 | 18 of 20 questions, all 47 code checks. | **Yes** |
| **MiniCPM5 15B** | iMac Pro 32 | 20 of 20 questions both times, 39 and then 44 of 47 code checks. | **Yes** |
| **Nemotron 3.5 Bolt E4B** | iMac Pro 44 | 17 of 20 questions, 42 of 47 code checks. Quick, and good for its size. | **Yes** |
| **Hydra 1.0**, 4B, trained by us | Mac Studio 110 | Plans a long task in 6 to 13 seconds. As a reviewer it caught 49 of 50 flawed short results, but 11 of 30 long ones. | **Yes**, for plans |
| **Nemotron 3.5 Lightning 30B** | iMac Pro 27 | 17 of 20 questions, all 47 code checks. In 3D scenes 15 points of 300. | **Sort of** |
| **Nemotron Cascade 3 30B** | iMac Pro 22 | 15 of 20 questions, 44 of 47 code checks. In 3D scenes 43 of 300. | **Sort of** |
| **Qwen 3.5 9B** | Gaming laptop 49, iMac Pro 16 | 55 of 78 pages from templates ran. 19 of 20 questions, 35 of 47 code checks. In 3D scenes 37 of 300. | **Sort of** |
| **MiMo V2.6 9B** | iMac Pro 16 | 20 of 20 questions, but 27 of 47 code checks. | **Sort of** |
| **Mistral 5 Nano**, 95B | Mac Studio 43, iMac Pro 11 | 26 of 26 facts out of a long text. It always thinks first, and it hasn't had much real work yet. | **Sort of** |
| **DeepSeek V4.1 Flash** | Mac Studio 3 to 8 from the SSD | Good answers, but a long one takes hours. The longest, 114,000 tokens, took ten. | **Sort of** |
| **Mistral 5 Flash**, 422B | Mac Studio 5 to 6 from the SSD | It runs, and it searched the web with its tools. Too slow for more than a question. | **Sort of** |
| **Nemotron 3.5 Bolt 74B** | iMac Pro 7 | 18 of 20 questions, 41 of 47 code checks, at a crawl: only 2.3 of its 25 GB sat on the graphics card. | **Sort of** |
| **Qwen 3.5 2B**, **Nanbeige 4.3 3B** | iMac Pro 56 and 22 | 13 and 11 of 20 questions. Too small to trust with an answer. | **No** |
| **Kimi K3.1 Pro** | Mac Studio 1.3 from the SSD | It runs. Too slow to use. | **No** |
| GPT-OSS 120B, DeepSeek R1 70B, Qwen3-Coder-Next | Mac Studio | What we used until early December. Qwen 4 took their place. | Stopped |

The questions had one right answer each, and the code checks came with five small Python jobs, thinking off. The six 3D scenes for the smaller models came with up to five rounds of "fix that"; Qwen 4 35B at 4 bits got 145 of 300 there, and a coding version of it 80.

**4 bits, 8 bits or full precision?** Qwen 4 35B answered 40 questions with one right answer. Without thinking it got 25 right at 4 bits, 24 at 8 and 24 at full precision. With a little thinking it was 40, 40 and 40. The 96 mails, eight at a time, say the same: 86 and 88 right at 8 bits, 85 to 93 at 4. At 4 bits it takes 25 GB and writes 91 tokens a second. At 8 it takes 61 GB and writes 68. At full precision it ran from the SSD at 9.

## Making things

| What we tried | Works? | What happened |
|---|---|---|
| Starting from a template that already works | **Yes** | In one night two models made 151 games and pages from templates that pass their own tests. 68 of 73 ran clean on a 27B model and 55 of 78 on a 9B one. |
| Pictures painted for a website, all in one style | **Yes** | Nine versions of one game's website, judged together: 8.0 points of 10 on average with painted pictures, 5.3 without. It was the pictures that made the difference, not the computers that painted them. |
| 3D models for a game, from words | **Yes** | A tool draws the thing, another turns the drawing into a 3D model with its textures, and characters get their bones. That took two to four minutes each. With a newer tool (TRELLIS.2, since December 25) it's under two, bones and twenty movements included. |
| 3D models of things cut out of a picture | **Yes** | Marble statues, a gate with a stone face, a black shrine: ten figures out of six moody pictures. Cut out first, each came back as itself. Not cut out, a column became a patchwork of the whole hall it stood in. About a minute each on the gaming laptop, two and a half to six and a half on the MacBooks. |
| Real stone on them instead of paint | **Yes** | The gate came back in the right shape, but painted like a quilt. We kept the shape, laid one of our own stone surfaces over it and darkened the folds. Nine figures got marble or sandstone that way, by hand, and look like it. Since 1.4.9 Chimera does it itself: for a thing that's ordered "of white marble", and when you say "make the statue oak". It takes about a second and no graphics chip. A material it doesn't have yet takes three to four and a half minutes on the Mac Studio. |
| The same for things made of several stuffs | **No** | A stool and a desk look better in one real oak than with their own paint. A chest with iron bands and a wagon look worse: everything on them turns to wood. Those keep their paint, and so do people and animals. |
| Cutting a thing out of its picture on a Mac | **Yes** | macOS can lift the subject out of a photo by itself, in under a second and with nothing to install. It cut 11 of 12 things cleanly out of busy pictures, and told us itself that it wasn't sure of the twelfth. Our old way, which takes off an even backdrop, ate half a marble torso. |
| A look over a finished game | **Yes** | `/fx` has 22 looks, such as film, video tape, Game Boy and moving letters. Qwen 4 35B on the big MacBook adds it to a game or a 3D scene in 11 or 12 seconds. "Everything should turn grey for two seconds when I lose a life" was right at once. |
| Sizes set by hand, and a model that goes on from them | **Yes** | In a churchyard with 25 things the chapel was made larger and the gravestones smaller with a slider. Asked for the chapel "half as large again" and then for the stones "a little larger again", Qwen 4 35B on the gaming laptop changed just those two numbers and left everything else alone. |
| Explanations with a diagram | **Yes** | Qwen 4 35B got a short note on when a drawing helps, and 14 questions. Five of the six about how something works came with one, none of the other eight. |
| Surfaces for a game, with their depth | **Yes** | One tool draws a surface without a seam, another (Comfy Tatami) works out from the drawing how deep, how rough and how shaded each spot is. 1½ to 3 minutes each on the Mac Studio. Moss and the stones of a crypt catch the light as they should. Small round things are a guess: the rivets on the same metal plates stood out once and sank in once. |
| Surfaces from any picture tool, mended | **Yes** | The gaming laptop drew ten in 20 to 35 seconds each, all asked to be seamless, and none was. Chimera finds where the pattern repeats and joins the edges there. After that nine of the ten could be used. |
| Short films with sound, from words | **Yes** | LTX-2.5 makes the picture and the sound together: five seconds at 1280 × 704 in five minutes on the Mac Studio. Four of four came out well. In one an old fisherman says his line into the camera. |
| Pictures turned into drawings made of shapes (SVG) | **Sort of** | Unlimited-SVG. A logo came back as 10 clean shapes in 9 seconds. A knight became a flat illustration, a painted sign lost some of its red. Once it went round in circles: a fox's head came back after a minute without its eyes, since most of its 14,000 tokens had gone into one shape that never ended. For a game's surfaces it's no use: a stone floor turns into a flat pattern. Still, a picture drawn first and traced after is clearly better than an SVG that a model writes by hand, and quicker: 10 to 50 seconds, against 4½ to 11½ minutes. |
| A game from one sentence | **Yes**, with help | From a tested shooter template. The big MacBook wrote it, the gaming laptop drew and modeled eight new characters and props, and the Mac Studio gave the characters their bones. Playable after 12 minutes. |
| 3D scenes in three.js | **Yes**, for big models | Six scenes, such as a drowned cathedral and a brass orrery. Hy4.1 Flash got 37 of 50 points on average in 15 minutes each, Flash Next 12 in 32. A second judge agreed 12 of 12 times. |
| 3D scenes, with stars from a person | **Yes** | 81 of them, without names. Qwen 4 35B got the most, 3.8 to 4.1 of 5 on three computers. Two models several times its size came after it: Hy4.1 Flash with 3.8, Flash Next with 3.4. The four other models got 1.2 to 2.3. |
| A day's pictures, scenes and small games, with stars from a person | **Yes** | 173 of them, without names: 3.4 of 5 on average. Twelve got all five, every one by Qwen 4. On the same 22 themes it got 3.5 on each of three computers, at 4 bits as at 8, in 1.8, 2.4 and 5.4 minutes a piece. A coding version of it got 2.9. Moving pixel pictures and small games did best (3.8 and 3.7), scenes after dark worst (3.1). |
| A few ready 3D models in such a scene | **No** | Two sizes of Qwen 4 made six night scenes twice, with 3D models from the gaming laptop and all in code. The things in them got better and the work quicker: 71 minutes for the six on the Mac Studio, not 104. The whole pictures didn't. The bigger one got 206 points of 300 with models and 212 without, the smaller one 173 and 161. A person's stars said it more plainly a day later: 2.6 of 5 with a few models among shapes built in code, 3.4 without. |
| A scene full of ready 3D models | **Yes**, so far | What it takes is many. Three computers drew and modeled 57 in one evening, at one and a half to four minutes each. Given 28 of them, a model dressed a workshop with 41 pieces in its first reply, in three minutes, and the scene ran at 61 pictures a second. Another took eleven minutes and three replies. No person has given these scenes stars yet. |
| Pixel art, point by point | **No** | Eight small models set every point themselves. A person called 0 of 43 sprites good. |
| Pixel art from a kit of shapes | **Yes** | Balls, boxes and roofs that shade themselves. With them the person called 20 of 66 sprites good. The kit has grown since. A set of six pictures, three tiles and a scene with all of them takes the big MacBook about two minutes, and the iMac Pro eight to ten. |
| Small pixel games, from a template and that kit | **Yes** | Qwen 4 35B wrote fourteen on the big MacBook, a fox in a winter forest and a battle in a library among them, in 3 to 7 minutes each. Four broke at first and a fifth had no fish in its sea, all over gaps in our kit. With those closed, thirteen run from their first reply. The fourteenth, a block world, needed one repair of its own. |
| Whole 3D scenes, with sky, water and weather ready-made | **Yes** | Eight requests, such as a lantern festival on a river, a windmill in a wheat field and a rainy street with neon signs. Qwen 4 on four computers made all 32, 27 of them with the first reply: about a minute and a half each on the big MacBook, two on the Mac Studio, four and a half on the gaming laptop, five and a half on the iMac Pro. In two the camera stood behind a wall. |
| Small 3D games with that weather, from one message | **Yes** | A clearing with wolves and a fire, a boat between rocks, a balloon over the clouds, a train in the snow. Three computers made 20, and 19 of them run, 16 from the first reply. The big MacBook took two to four minutes for one. They look good, but not all play well: one is too dark to see much, one washed out, and in one all stations count as passed at the start. |
| Whole pixel pictures that move | **Yes** | A lighthouse in a storm, a market in the rain, a night train on a viaduct: six such pictures by Qwen 4 on each of four computers, with the same kit. 22 of the 24 came with the first reply, the big MacBook's in 1 to 3 minutes, the gaming laptop's in 4 to 7. With the kit as it had been a few hours before, one of five stood still and two broke. |
| The same with smaller models | **No** | Qwen 3.5 with 2 and with 9 billion, MiMo with 9, Nemotron with 30. Some of their pages ran, but showed loose blocks and shapes, no picture. Qwen 4 has 35 billion, of which 3 work at a time, and is the smallest that could. |
| A spec sheet and building blocks for Blender | **Yes** | A 9B model doesn't know how long an excavator's arm is. With a sheet of real sizes, ready-made parts and a check that measures the result, all seven machines passed in 41 minutes. |
| Short commands instead of Blender code | **Yes**, for clean-ups | 20 jobs on 3D models, five small models each way, with [Chimera3D](https://github.com/wo1fs-1fx/chimera3D)'s commands or with Blender code: 45 of 100 right against 32. Commands won at cleaning up a model (17 of 25 against 4), code by a little at building one from shapes (12 of 30 against 10). |
| Thinking off, with a template | **Sort of** | 116 seconds a page, not 182. 16 of 18 ran clean, against 17 of 17 with thinking. |
| A 3D game from one picture | **Sort of** | Four versions got 3.75 to 6.25 points of 10. None gave an error. The judges found rocks that bury the path, statues over a pile of plinths, left and right swapped, and a mouse that never turned the camera. |
| A game with no template to start from | **Sort of** | One page of 35,000 characters had four mistakes one behind the other. A window of 32,000 tokens held about two rounds of repairs. |
| A room or a landscape, rebuilt from one photo | **Sort of** | A castle picture became 12 textured objects in 23 minutes on the gaming laptop. From the photo's own side it looks right. Whatever the photo doesn't show is a guess. |
| A whole book from one message | **Sort of** | 29 pages on a series of games, with covers from the web. It took ten messages and close to five hours, most of them for checking facts and mending pages. The first version had games in it that don't exist. |
| A platform game from one prompt, by eight small models | **No** | Eight models on the iMac Pro, one try each. None could be finished as a proper game. |
| A brand-new 3D library | **No** | We tried a WebGPU library (vgpu) that no local model has learned. One scene had taken two Qwen 4s 9 and 20 minutes in three.js. In the new library it was still black after 39 and 45. |

## Checking the work

| What we tried | Works? | What happened |
|---|---|---|
| Playing every page in a hidden browser first | **Yes** | It finds what broke before a person does. A checker that also scrolls, presses every button, sends forms and tries ten screen widths raised no false alarm on 41 good pages and sites. |
| Quoting the line that broke | **Yes** | Told only "line 414", a model sent the same page back. In 3D scenes, two pages were mended 4 times out of 4 with the line, and 0 out of 4 without. |
| Saying why a picture is black | **Yes** | 12 of 42 scenes in one night ended black, eight without an error that said why. Told the reason (the camera looks at a wall, no light, fog), a model mended 3 of 3. Without it, 1 of 3. |
| The program's real names beside an error | **Yes** | 18 of 21 crashed Blender scripts were fixed, against 11 without the names, with half the tokens. |
| One entry, one article | **Yes** | Two helpers with web search went over a book and passed nearly all of it. Then a model got one entry at a time, with nothing beside it but that thing's Wikipedia article. In 15 minutes it listed 151 things the articles don't say or say otherwise. After one round of corrections it was 52. |
| A little thinking, for a checker | **Yes** | On the gaming laptop a small version of the same model found 21 of 58 of those without thinking, and 55 of 62 with a little. |
| Measuring a document | **Yes** | Chimera reads a finished PDF itself and names titles alone at the foot of a page and lines cut in two. One book had eight such titles. Its maker had looked at every page, two helpers had too, and none of them noticed. |
| A robot that has to win the game | **Yes** | Whoever writes a small game also writes a robot that plays it, with a person's hands: no faster mouse, no quicker fingers. A program lets it play twelve times, and lets nobody play, and somebody who presses anything. Of 23 first versions 7 were without a fault. Six broke, eight ran but couldn't always be won, and two were won by pressing anything or nothing. In the end every robot won its game 12 times of 12. The last one, a bat that flaps through a cave, came out only when its description was made simpler, after nine tries. A script of ours let the robots play: Chimera can't do that by itself yet. |
| Counting arms | **Yes** | A model that sees counted the arms of 38 drawn characters before they got their bones. It caught all 4 with extra ones, and nobody else. |
| Telling a model in words what changed | **Yes** | Given one measured line ("Cab moved 0.30 m back"), three models named the part and the change 81 of 81 times. From pictures, the best of them managed 48%. |
| Saying what isn't in the picture, and where to put it | **Yes** | A cat was asked for and built, but the camera didn't see it. Told only that, two models did nothing right in four tries. Told another place for the camera, tried out by drawing the scene small, they had the cat in the picture, but some pictures were the worse for it: from forty meters away a whole market is a row of dots. So now each missing thing is moved to where the picture has room for it, and the scene is drawn once more. Told those places, models had everything in the picture after one try, in five scenes of five. |
| Measuring which way up a model's paint lies | **Yes** | Along the seams of 3D models: 41 of 41 that lay upside down were noticed, and none of 41 good ones was accused. |
| Measuring whether a character's skin follows its bones | **Yes** | Moved as it walks, reaches and aims, a good one hardly stretches above the hips. 13 of 14 broken characters were found, and so were all 120 with a fault put in on purpose. One of 44 good ones was accused. |
| Showing finished 3D models to a model that sees | **Sort of** | Two models were shown 304 pictures, some of faulty 3D models: Qwen 4 35B judged 222 right, Qwen3.8 27B 219. Asked whether a thing stands right, they missed one in five that didn't. Asked which of six positions is right, they do well, with 79 and 76 of 82 right. Still, one turned a shachihoko over, a roof ornament whose fish belongs on its head. So a look alone changes nothing. |
| Measuring what hangs in the air | **Yes** | "Best one, but the lighthouse is floating," a person wrote about a scene. Its model had looked at two pictures of it and seen nothing. Told how far it floats, it mended the scene 3 of 3 times. |
| A program that sends back what breaks a rule | **Yes** | The mails had rules a program can check: name the order and the amount, stay under 80 words. It knows the rules and never the right answer. Of 83 mistakes in eleven rounds, 37 were only a missing order number, from none to eight in a round. With such a check one round went from 85 right to 93, for half a minute of work. Two others had nothing of the kind. A script of ours did it. Since 1.4.8 Chimera does so itself in a pile, with rules it reads in your request. Held against nine of those rounds, it would have sent back 29 answers, all of them with a real fault, and none that was right. |
| A model that looks at the finished picture | **Sort of** | Of 40 Blender scenes it caught 15 of the 27 broken ones, and none of the 13 good ones by mistake. It says whether things are there, not whether they look good. |
| A memory of every round | **Sort of** | An excavator built over 12 rounds. Without a memory a model sent the same build back in 19 of 45 rounds, with one in 8 of 71. But the machine at the end wasn't reliably better. |
| Asking a model which of two pictures is better | **Sort of** | Shown a pair twice, the second time with the two swapped, a model that sees gave the same answer for 26 of 30 pairs of different scenes. For two versions of the same small game, which hardly differ, it said "the first one" 34 of 44 times. So ask twice, and count only what it says both times. |
| Judging a repair from one large picture of the exact second | **Yes** | From two sheets of four small moments each, Qwen 4 35B voted against a clear repair (2 of 6 for it). From one large picture of each version, at the very second in question, in both orders and with "the same" allowed, 11 of 12 votes on two real repairs were right, and 5 of 6 for two takes of the same thing. Any word that hints which one is newer makes it say "the second". |
| Three to sort the critics' notes, not one | **Yes** | One model put 22 notes together into 10 faults, six of them named by two critics or more. Another made 17 faults of nearly the same notes, and only one named twice. When three sort them, and two notes belong together if two of the three say so, it comes out about the same every time. |
| Letting a program say no as well | **Yes** | The judges let a repair pass that made a whole night scene half as bright. A program measures that now. But the same rule also turned down the best repair of the evening, which took a glaring fog away. So it holds only for whoever does the light. |
| Finding why a game doesn't do what it should | **Sort of** | Twelve small games with one planted fault each, for one model in two roles. It found ten of the twelve at least once, and got 33 of 63 tries right. |
| Saying why a loop never ends | **Sort of** | With the reason and what would end it, two models mended a loop in 6 of 8 tries. With the reason alone it was 3 of 6, as often as without. |
| Fixed rules, to spot a broken 3D scene | **No** | They compare what the scene holds with what was asked for. Of the same 27 broken scenes they caught 4. |
| Judging motion from still pictures | **No** | Shown one picture or nine moments of a scene, two models named a fault in 15 of 16 answers, also for the scenes that had none. |

## Speed and memory

| What we tried | Works? | What happened |
|---|---|---|
| Giving each step to whoever will finish it first | **Yes** | One long task went from 342 seconds to 178. Before, the biggest model got every step. |
| A model from the SSD, when it doesn't fit in memory | **Yes** | A 98 GB model writes 32 to 38 tokens a second on the Mac Studio. A 66 GB version of it writes 8 on the 2017 iMac Pro, with an 8 GB card. |
| Moving more of that work onto the Mac's graphics chip | **Yes** | Over 80% faster on one prompt. It's part of [InferSSD](https://github.com/wici-ai/inferssd) since its December 22 release. |
| Two SSDs as one | **Yes** | 26% faster for a model whose speed hangs on the drive, from 3.5 to 4.5 tokens a second. |
| A 98 GB model on a 96 GB Mac | **Yes**, just | 29 GB of it is a lookup table that can stay on the drive. 48 tokens a second instead of 38, but little room is left for anything else. |
| Two MacBooks joined by a cable | **Yes** | A 60 GB model that neither can hold alone writes about 29 tokens a second. |
| A model bigger than the graphics card | **Yes** | On the iMac Pro's 8 GB card, models of 19 to 36 GB write 17 to 31 tokens a second with the processor's help. They did best there. |
| A window twice as long as the model was trained on | **Yes** | 108 of 110 things found in 521,000 tokens of code. It writes 15 tokens a second there, against 38 in a short chat. |
| Four answers at once from one computer | **Yes** | Qwen 4 35B on the Mac Studio writes 74 tokens a second for one answer and about 170 for four together. The 96 mails took it 5.5 minutes that way instead of 9.8, and were just as good. At 8 bits it was 6.6 instead of 14. Chimera still asks it one thing at a time, so that's unused. Beside four more computers it brought nothing: a pile of twelve pieces can't be shared by eight. |
| Real work at the far end of a long chat | **Sort of** | Eleven jobs with three planted mistakes: 42 of 43 points at 100,000 and at 200,000 tokens, 38 at 460,000. It still found the mistakes there, but lost count of its own answers. |
| A window three times as long | **No** | At 780,000 tokens it found 55 of 59 and wrote 11 tokens a second. |
| One model split over Wi-Fi | **No** | 18 to 22% slower than the Mac Studio alone. Each token waited about 32 milliseconds on the Wi-Fi. Over a cable it's under 1. |
| Training a small worker model of our own | **No**, so far | Six rounds of making training data with local teachers. Bad examples went from 55% down to 6%, then up to 24% as we asked for more. Nothing is trained. |

## Mistakes, and what fixed them

<details>
<summary><b>Working with helpers</b> (28)</summary>

| Mistake | What happened | What fixed it |
|---|---|---|
| Critics that couldn't see | Helpers got words, not pictures, and judged a page's looks from its code. | Give them the page, the picture or the PDF itself, and let only a model that sees judge looks. |
| Testers that only read | Asked whether a game works, a helper read its code and guessed. | Let it play the game or run the script. If it answers without trying, send it back once. |
| Helpers that never saw the text | A plan said to answer mails 1 to 8, and the computers with that step asked where the mails were. | Send the person's own text along with every step. 24 mails went from 93 points of 100 to 100. |
| The strongest computer sat idle | The Mac that asked had the quickest model, but it was too big to lend, so its own network didn't know of it. | Let the computer that asks take steps too. The 24 mails then took 4.8 minutes, not 11. |
| One slow share | Five of six shares were done after 8 minutes. The sixth sat on one computer for 25. | When nothing is left to hand out, a free computer does the late share too, and the first one done counts. 32 minutes became 16.6. |
| Untried models that looked quick | By a short timing, one that had never done real work looked quicker than the one that does it well. It thought for 25 minutes about a share that takes 5. | Go by how long real steps take on that computer. |
| Listed speeds | A MacBook's model listed 52 tokens a second and wrote 4.7. It had been given a million-token window on 36 GB of memory. | Size each window to the memory it runs in. With 128,000 tokens it writes about 40 again. |
| One busy computer | Something else kept a MacBook's processor busy all night, and its model wrote half a token to 2 tokens a second. The lead waited for it. | Watch each job's speed, and move one that crawls to a free computer. |
| A lead that waited for everyone | Answers were handed over only once every helper was done. Over four runs that cost 41 minutes. | Hand over each answer as it comes. |
| Advice nobody picked up | A list of 7 mistakes in a game was ready at minute 22. The lead asked for it at minute 52. | Hand it over with the lead's next step, whatever that step is. |
| Reviews done twice | Asked to think hard, helpers used up their room before they answered. All 8 reviews came back empty, 125 minutes of work. | Give a thinking job more room. If it still runs out, have the same model answer from the thinking it did. |
| Jobs that ended with the reply | A reply had 60 tool calls, and running out of them stopped the helpers in the middle of a review. | Let jobs outlive the reply that started them. |
| A lead that didn't know its team | Nobody had told it which computer it ran on or what the others have. It spent much of its thinking on guesses. | Tell it with each message: who takes jobs, with which models, how fast, and which of them see. |
| "It can't see," when it could | A lead was told a model can't see pictures. It can. On that computer it only held too little at a time. | Give the true reason, and the job to a model that has the room. |
| Helpers whose time ran out | Two were stopped after 45 minutes. One had written its whole report, and all of it was lost. | Hand in what's there, and tell a helper how long it still has. |
| A fast laptop that counted as slow | One job was far too long for its time. After that its computer was passed over for hours. | Go by how fast it wrote, not by whether it finished. |
| A question that held up a computer | A chat waited for a click, which counted as work. The strongest computer sat out a job. | After half a minute without an answer, let it take other work. |
| A helper that repeated itself | It had its findings after half a minute, then wrote them out over and over for twelve. | Stop it when it says the same things for the third time, and keep what it had. |
| An idle model that blocked its computer | A graphics card holds one big model. With one loaded and idle, the laptop sat out all the 3D work of a night. | An idle model stops as soon as other work needs the card. |
| No room left to draw | A chat model stayed in a MacBook's memory after its job, and the picture tool crawled beside it. | It steps aside now. The same round took 9.1 minutes, not 27.7. |
| A small question that stopped a big model | A 4B model was loaded beside a big one for a yes or no. The big one found no room to compute, and every answer after that was an error. | The small one leaves right after its answer, and a stuck server is started anew. |
| A desktop that looked like a game | A model that works for another computer makes room for its own person's programs. A laptop's desktop took about a quarter of its card while a step ran, so the model there stood still half of the time for nobody. | Leave out what draws the desktop. After that the model never stood still for it again. |
| A minute that began anew | With some graphics cards we can't tell who uses them. There a model stands still once a minute, to see who else wants the card. The minute began anew with every job. Played through on a made-up computer, it made room for a game during one long job, and never during 25 short ones. | What one job has found out holds for the next. |
| Planning every plank | For a small shop in 3D a model that was to think only a little took 11,000 tokens, and its walls hung in the air: it had put each thing where its middle belongs, not its foot. | A kit builds what's always the same, a program measures each piece in a hidden browser and says what's off, and the model doesn't think at all: 3,000 tokens, and it stands. The six hardest of the tiny games were tried with a little thinking, too: 5,000 to 24,000 tokens a reply instead of 2,000, and every first version still had a fault. |
| A wish before the reading | Ten replies, and "at the end one line about them". The model read the wish first and the ten replies after it, went on writing replies, all ten twice more, and only then came the line. Asked for a list of 30 customers that others would work from, it made the whole table the list was for. | Say what's to be written last, after everything there is to read. Then 20 of 20 lists could be used, where it had been 3 of 6. And a program cuts out answers that are there already. |
| Programs taken for short | Sixteen small shops in JavaScript, thought to have 500 tokens each, had 2,700. Every part was cut off in the middle and sent back for the rest. | The first answers say how much room the next ones get. So far that was tried with a stand-in for the model only. |
| Four chats, one folder | They had begun in the same instant with the same words, and were given the same folder. One was to look at a bridge and wrote about an observatory in the snow: it had got another chat's picture. | A folder is its chat's from the moment it's made, also while it's still empty. |
| Two pictures the wrong way round | Models that see held two pages against each other, in both orders. We turned the letters A and B round, but Chimera hands attached pictures over sorted by name, so the pictures never moved. 77 of 155 answers belonged to the wrong page. Asked rightly, four of seven votes name another winner. | Name the pictures so that they sort in the order the question speaks of, and look at one real question before counting a hundred. |

</details>

<details>
<summary><b>Games, pages and pictures</b> (53)</summary>

| Mistake | What happened | What fixed it |
|---|---|---|
| Looking without touching | A model opened its own pages 99 times in one night but could only look. To see its games played, it built hidden switches into them. | Let it click, type, hold keys and open a page at a phone's size. |
| Our own note, sent back as the answer | When a small model's change didn't fit, we asked for the whole page. Four times it sent only the line we had put in place of an older version. | Ask once more with nothing but the page and the request. All four came whole, and one of them ran. |
| Pages too big to mend | A model with a window of 32,000 tokens turned down every change to a page over 45 KB, since room was kept for writing all of it again. | Keep room for the changes alone. |
| Ground nobody could see | A game drew its ground facing down. It ran without errors, and the model never knew. | Read the 3D scene itself and say what's wrong in it. |
| A phone menu that broke after scrolling | Three of nine sites had one: the top bar turns to frosted glass and squeezes the open menu. The checker had only opened it at the top. | Open the menu again further down. |
| A model that didn't ask for pictures | It cut the same three up to fill 21 places on a five-page site. | Count the pictures against the places they fill, and say so. |
| Paintings that came out as photos | "An oil painting" stood at the end of a long description. | Say the style once for the whole set, and put it first in every request. |
| Four arms | Characters are drawn over a grey mannequin. A tool that edits by instruction got words meant for one that paints over: 2 of 6 had extra arms. | Say where the two arms are, and that nothing else is beside the body. 27 drawings later, every one had two. |
| A knight that walked backwards | From behind, a figure fits its pattern about as well as from the front. He was turned round for less than half a millimeter. | Look at his toes. |
| Trees with white frost | They were drawn on white, and bits of the paper stayed between the twigs. | Draw them on bright blue and cut out by that color. |
| A sky with a seam | The picture went round the horizon three times, every second time mirrored. | Four times. |
| Settings nobody asked for | A small model that reads a request made up steps and starting numbers. 3 of 24 plants came out as flat black shapes. | Take a tool's settings only from a request that names them. |
| Templates that made models escape text | Docs pages kept their text in JavaScript strings, and one apostrophe broke them. | Keep content in plain blocks the page reads itself. Sites went from 2 of 3 running to 8 of 8. |
| Thinking that ran on | A 27B model spent over 15 minutes on a small platform game, mostly thinking. | Turn thinking off for work that starts from a template. |
| A check that went silent | The model that counts arms was removed to free space. The check stopped, and nothing said so. | Let the next model that sees take over, after a test. |
| A small idle model in the way | A picture tool ran out of memory 4 of 4 times. A 3.5 GB model was still on the card beside it, doing nothing. | Have idle models leave before a picture or 3D tool starts. |
| "Null", and nothing more | Two games in a row were written without the canvas they draw on. All a browser says of that is "cannot read properties of null", and the model changed something else. | Say what's missing: nothing on the page has the id `game`. |
| Repairs that were right but for a slip | Of 38 replies whose changes didn't fit their page, 11 could mean only one thing: a mark written another way, a line skipped, a change the page already had. | Put those in. Writing the whole page again takes a slow computer seven minutes. |
| A coat with its lining out | 3D tools have their models drawn from both sides. A yellow oilskin showed dark patches where its lining came through. | Draw a closed model from its outside alone. |
| A sky with an edge | Games hung their sky on a ring round the map, and whoever looked up saw where it ended. | Make the drawn sky into one that goes all the way round and overhead. |
| A message that named the wrong cause | A squid was drawn larger than its picture. Our kit cut it off, then said that nothing in it moves. The model changed how it moves, twice. | Make the picture as large as what's drawn in it. |
| Pictures nobody saw | A catapult game showed plain boxes, though its model had drawn beams, goblins and a sunset. It had asked `if (window.Pixel)` first, and our kit was a `const`, which isn't found there. No error came. | Put a library on `window`. |
| A sea without fish | A penguin game placed its fish by `art.w` and `art.h`, and our kit had only `width` and `height`. No error came. The sea just stayed empty. | Offer the short names too, and look at every game while it's being played. |
| A name that was taken | A drawing called our kit's `rand`, and most of our game templates have one of their own. The ice of a sledge race came out plain grey. | Have the kit bring its own helpers into the drawing. |
| A line quoted from memory | A small model added a look to its game with one small change, but quoted the line above the place wrong. We turned the change down and asked for the whole page: 20,000 characters again, for three new lines. | Put new lines between the two they belong between, when those stand together in only one place. |
| A script cut in half | A model put its three lines into the middle of the page's own script. The code after them stood on the page as words, and our check said that it ran. | Count a page's script tags before and after a change. |
| Arrows to boxes that weren't there | In 5 of 28 diagrams, arrows named a box inside a group by its short name, and the drawing program made an empty new one. | Look for the box that was meant, first in the same group, then around it. |
| A loop that started itself twice | A small game asked for its next frame on its title screen and again in its loop. That makes two rounds, then four, then eight, and after a second the window stood still. No error came, and all our check said was "didn't finish in a minute". | Count how often a page asks for the same thing in one frame, and name both lines. |
| A scene that trembled on the spot | Its clock began anew with every picture, so each showed the first sixtieth of a second. The page ran, and nothing was wrong with it on paper. | Look at the page as it would be three seconds later. When nothing has moved, name the line that works out the time. |
| Lamplight like a yellow plate | A model lit a room with 2,800 see-through boxes, one inside the other. Our pixel kit knew no see-through colors and drew them solid. | Set such a color on its share of the points, so that the room shows through between them. |
| A picture that went black | Our kit made a small canvas for every shape in every frame: 67,253 in six seconds. The browser gave up and dropped them all. | Draw on a few shared ones. Seventeen do, and a frame takes 2.6 milliseconds, not 40. |
| "There is no color stone-dark" | In twelve chats a page broke over a name like stone-dark, pinkish-white or stormRock. Anybody can see what they mean. | Mix what's known of a name, and refuse only one with nothing in it. |
| A camera inside a pillar | A ruined cathedral, built in 80 seconds, and all one saw was the edge of two stone blocks. The page ran, nothing was dark, no error came. | Draw the scene small, on the processor, and measure what stands close before the camera. Told of it, both models that had done this put it right, six times of six. |
| The sea inside the boats | Every boat had the scene's water in it, since its floor lies below the waves. From above it was a wooden ring on the water. | Find the hollow the way rain would fill it, and lay an unseen lid over it just before the water is drawn. It takes a few milliseconds, once for each boat. |
| Mist with a straight edge | Banks of mist stood in the water and ended there, in a line across the picture and once right through a boat. | Let them thin out just above the water or the ground. |
| One point that blackened a whole scene | A wreath's outline folded back on itself, and one point of it faced nowhere. Its light wasn't a number, and the glow carried that over the whole picture. | Our scene kit turns such a point into a black dot before the glow comes on. |
| Pages that showed nothing from a folder | They ran in Chimera. Opened with a double-click they stayed black, since a browser refuses a page there the kind of file our kit came in. | Make the kit a plain script. |
| A helper that wasn't to blame | A castle's page called one small helper forty times, once with the shape and the stone the wrong way round. We told the model the helper's own line. Five times of five it changed something else. | Name the line that called, too, and what it handed over. On six such pages 16 of 18 repairs were right that way, and 7 of 18 without. |
| A start button nobody pressed | We play each page before the reply is done: Space, Enter and a tap in the middle. A balloon game waited for its "Launch" further down, so nobody would have heard what breaks behind it. | Press the button on a start screen, whatever word it has, but never "Reset". |
| Pages that weren't broken | Our Wi-Fi stood still for half a minute, three.js didn't come, and two models were asked to mend pages that were fine. | See who is late. When it's the internet, wait longer, and else say that the page couldn't be played now. |
| A browser that fell silent | About one hidden Chrome in 200 waits for good when it starts beside others, since on a Mac they share one store of shaders. Its page was said to have a script that never ends. | Open the page in another one before you blame it. |
| A game nobody could win | Its end wanted a door that is open and not "opening", and that word never went away. The checker read past it three times. | Run the check once more, and note of every condition on the way whether it was ever true and which line had set it. |
| Checks that couldn't fail | "A block is placed" came out right before anybody had placed one, since the ground is always near. 12 of 64 checks were still right with the keys dead. | Run each once more that way, and write those anew. |
| Checks that were wrong themselves | Too early, the wrong key, a meter short of the door. The mender bent the game to them: a balloon that rose on for a moment became three times as heavy. | Look at the check first. One that was only in a hurry gets three times the time. |
| A color with a word in it | Qwen 4 writes `#2b3category` where it means a color, on 11 of its 676 pages. A browser passes over that, so one stone stood there in plain white. Written as a number it stops the page. | What the word begins with is right. Work the rest out from it. |
| A clock that was asked twice | three.js's clock gives the step since it was last asked. Models ask it for the time first, so the step is nothing, and all that moves stands still. No error came. | Put it right before the page is played. |
| Paint that lay upside down | 3D models made on a Mac had the right colors in all the wrong places. We took it for poor paint and painted them from one picture instead, which smeared every side it didn't show. | Look at the seams: the paint only had to be turned over. |
| A gate like a quilt | One stone gate came back in crates, window panes and leopard skin. We called it poor paint again. This time it was us: Chimera compares all the faces of a model to see which way up its paint lies, and the gate came out the same both ways. | Compare only the seams, where two pieces of paint have to go on from one to the other. Of 567 painted models that changes two, the gate and a bench, and both are right now. |
| A tree that came as a board | One 3D tool (Hunyuan3D) can't hold on to thin twigs. A bare tree became a stump with a huge flat board through it, an oak nothing but two boards crossed. In a scene such "trees" are the first thing you see. | Look for what no real thing has: a sheet flat to the last digit, in the very middle, edge on. That finds all three among 745 models and no other, while "a large flat side" also accused crates, gravestones and a bookshelf. The picture then goes to another tool: TRELLIS.2 made the same tree well. |
| A wall before the camera | A scene with 53 things in it showed one of them. Its camera stood behind a wall of its own, and the page counted as fine. | Draw the scene small, and see which of the things asked for are in the picture. |
| A lamp that burnt the picture out | The lamp of our kit was a point. In a cauldron it burnt out a third of the picture in green. | Make it as wide as a lantern. |
| A tool left in the box | 4 of 148 pages used a piece of our kit they hadn't taken out of it, and didn't start. One whole room full of things stayed black for want of the word `fire`. | Put the pieces on `window` as well. That page shows now. |
| A bookshelf that wasn't there | For a second bookshelf a model made up a file, `bookshelf2.glb`, in 2 of 3 tries. | Show in the example how one file serves twice, and name the files there are when one is missing. |

</details>

<details>
<summary><b>Reading, facts and documents</b> (10)</summary>

| Mistake | What happened | What fixed it |
|---|---|---|
| Checkers that stop at the date | Two helpers looked up each game's date and studio, found them right and passed the rest, a mission that doesn't exist among it. | One entry at a time, with only its own article beside it. |
| Facts from pages it had forgotten | A helper read up on seven games, then wrote about all of them. Five pages had left its memory by then, so it made those five up. | Write each part right after reading for it. |
| Names nobody had read | Beside a correct date, one game got a map editor that never existed. | Look for every name and figure of an answer in what its writer has read, and send back the ones that stand nowhere. |
| A picture seen only as a whole | A model gets a picture at most 1,024 pixels across. One wrote 22 scripts to enlarge four photos. | Let it ask for a part, shown as large as the whole was. |
| A report nobody let it open | It had to download a PDF first, and a download asks the person. At night nobody answers. | Read a PDF on the web like a page, and save nothing. |
| Scripts that started from nothing | Each ran in a fresh copy of the folder and couldn't open what the one before had made. | Carry over what earlier scripts made. |
| A lead that lost its plan | Fourteen corrections it had just worked out made way when its memory was full. In the next step it made up others. | Have it write itself notes first, while everything is still there. |
| Web pages that talk to your model | A page can hide instructions meant for AI. Our first rule against that dropped 64% of the text of a NASA page. | Leave out only what no visitor could ever see, and lines addressed to AI models. That dropped nothing on 30 real pages. |
| The right page, the wrong eruption | A table of volcanic eruptions from 2025 and 2026 gave one of them the 36,417 dead of 1883. The figure stands on its page word for word, so every check let it pass. Its readers had been told to take an older year's figure rather than none, which is right for how many people live somewhere. | Where each row is something that happened, tell readers its day, and to take only what's said of that one. Something of another event was in 12 of 46 answers before and in 1 of 69 after. |
| Manual pages found, but not first | 20 everyday questions about a 720-page manual: the right page came first for 8. | Have a small model sort the 20 best finds. Then it was 15. |

</details>

<details>
<summary><b>Models, windows and memory</b> (12)</summary>

| Mistake | What happened | What fixed it |
|---|---|---|
| A model that couldn't read past 3,000 tokens | In Ollama 0.40.21, Qwen 4 called a working template "corrupted". It couldn't see past about 3,000 tokens. | One setting in the model's config. Test yours: paste a long file and ask for the lines after one near its end. |
| Models guessing their own limits | One guessed it had 16,000 to 32,000 tokens of room when it had about 470,000, and stopped after 5 of 14 files. | Tell every model which model it is, where it runs, its window and the room its reply has. |
| A reply that never stopped | A 27B model repeated its answer for 11 minutes, since its program ignored the window. | Cap every reply at what its window leaves. |
| Models that could see, but didn't | A model keeps its sight in a file of its own, and three of ours had come without it. Nothing said so. | Tell from the model's own file which one fits, and add it. |
| A window that stayed short | We stretched a model to read twice as far. Its server still gave each chat the old length. | Ask the server what a chat really gets, instead of trusting the setting. |
| Two big models at once | Changing the lead left both loaded: 51 and 61 GB on a 96 GB Mac. | An idle model stops when the one you picked needs its room. |
| A computer called too small | The iMac Pro has 8 GB on its card, so it lent no model over 7. With its processor it runs 36 GB well. | Time every model where it runs, and go by that. |
| A long job cut off without a word | The room for one answer was counted over all 41 steps of a job. | Count it for each step, and ask for a last word near the end. |
| Thinking that filled three windows | A coding model on the iMac Pro thought about one game for 70 minutes. Twice it wrote itself notes and thought again, and then it had room left for a third of the page. | After the second time it has to answer without thinking. |
| The biggest model got all the work | All three steps of a long task went to a 70B model that writes 15 tokens a second. Two quicker computers did nothing. | Pick by time, not by size. |
| Long texts lost through one graphics driver | On the iMac Pro, InferSSD lost everything after the first 2,048 tokens of a text. It read an index before it was written. | We found the cause, and InferSSD took in [our fix](https://github.com/wici-ai/inferssd/pull/875). |
| Writing in circles | A small model wrote the same lines for 12 minutes, 61,000 tokens in all, until its room was used up. | Look for a stretch that comes again and again, word for word or but for its numbers, and stop there. Held against 6,218 texts of ours it found 11, all of them real. |

</details>

<details>
<summary><b>Testing itself</b> (8)</summary>

| Mistake | What happened | What fixed it |
|---|---|---|
| Two graphics programs at once | A video test took 88 GB. A second copy was started beside it, the drive's swap filled up, and the Mac restarted in the middle of the night. | One program on the graphics chip at a time, and Chimera now stops whatever fills a Mac's memory. |
| One model, two windows | A test asked Qwen 4 with a window of 131,072 tokens while another one was still using it with 65,536. Ollama had the first wait until nobody was left in the small window: 20 minutes without a word, and the test gave up. | One window for everybody who tests on a computer, and begin only once the model is really unloaded. (Chimera itself has lined its own requests up for this since 1.6.2.) |
| Hidden browsers that left themselves behind | On a Mac, each headless Chrome copies its whole app to a hidden folder and leaves it. A day of tests made 26,800 copies. | Start it with `--disable-features=MacAppCodeSignClone`. |
| A form that's explained far above | Mails were answered in small parts, each with the shop's rules first. The lines on what goes into which field stood 14,000 characters before the end. In parts where a store credit was the exception, 8 of 72 replies promised the right one and had a 0 in its field. | Repeat those lines where the model begins to write: 1 of 72, and 68 entirely right instead of 63, for a sixth more time. |
| The later save that knew less | Two parts of a task ended at almost the same moment. The chat was saved twice, and the second time with the state from just before. In 1 of 36 test runs on a crowded computer the finished reply lacked 3 of 24 mails. | One save at a time, and none after the end. And run every test dozens of times side by side: alone it passed every time. |
| A folder made in one being deleted | A test did that 20,000 times, and macOS never gives such a place back. In the end no program could open a file. | 40 times is enough for the test. |
| Stand-ins better than the real thing | A made-up server always printed a line that the real one prints only when asked. The test passed, and the first real start failed. | Make stand-ins behave as the real program does by default. |
| Writing down what we remembered | We wrote that seven models had come without the file they see with. It was three. The other four had theirs, and their computers hadn't said so. | Work every number out again from the raw records first. |

</details>

## Every test, by date

<details>
<summary><b>January 2027</b></summary>

| Date | Test | What came of it |
|---|---|---|
| Jan 1 | Facts for a page, looked up by four computers while a fifth builds it | The globe of 16 earthquakes and eruptions from the day before once more, with Chimera 1.6.4 (one Mac Studio stood in for all five). Alone, the model had made up 6 of the 16 events, and 59 of 85 values were right. With the facts looked up, every event was real. The first version had 108 of 118 values right; the last one, with everything mended that the first had shown, 129 of 133, and no event twice. It took 32 minutes, ten of them for the lookup, and two AI readers then checked each value on the web without knowing how the page was made. Of the four that are wrong one matters: an eruption of 2026 has the strength of the one in 1883. Then with the five real computers, for a page on the eight longest suspension bridges. The others had their list after four minutes, each of its 32 values right, but with the ninth longest in place of the fourth: on a second reading one small model had thought that one might not be a suspension bridge. Six of the eight had no place for the map either, because we ask Wikipedia only for the places it marks as the main one. The model that built the page noticed both and put them right, so the finished page has the right eight. |
| Jan 1 | The 30 customer mails from the day before, with 1.6.3 and with 1.6.4 | Qwen 4 35B at 8 bits on the Mac Studio. With 1.6.3: 218 seconds, three letters in the wrong language, 12 without the order number. With 1.6.4, four times: 37 to 78 seconds, and none of the 120 letters in the wrong language, to the wrong person or without its number. A program had sent 3 to 11 of them back each time. Shared out over all five computers: 38 seconds, and just as right. What it doesn't watch is their length: 9 to 22 of the 30 had four sentences or more where fewer than four were asked for, against 6 with 1.6.3. |
| Jan 1 | A long job that goes on by itself | The same globe. In 65 steps the model found that an earthquake of 2025 had the 24,000 dead of one in 1939 and put that right, added the six events that were missing, and mended three faults of its page. After 60 of them, where a reply used to stop, it went on by itself to its answer. |
| Jan 1 | Ten faults in programs and twelve claims, by one computer and shared out | No difference in what came back: all ten faults mended and 11 of 12 claims judged rightly, both ways. Shared out, the faults took 31 seconds instead of 96, the claims 50 instead of 58. |
| Jan 1 | Is a row of a table an event or a thing? | Our first version went by the words in the plan and took 15 of 42 tables of things for events: films about a war, museums about a war, festivals. Now it's none of the 42, and 24 of 29 tables of events are seen. World Cups and Olympic Games aren't. |

</details>

<details>
<summary><b>December 2026</b></summary>

| Date | Test | What came of it |
|---|---|---|
| Dec 31 | One computer alone against all five, on eleven prompts written by other chatbots | Picked by a person who didn't know which was which: one alone 8, all five 1, no difference 2. Eight AI readers, seven of whom didn't know either, then checked the facts and played the games. What looks better isn't always right: of 16 earthquakes and eruptions on the globe that was picked, 6 never happened, and a quarter of what its mountain atlas says is wrong. The facts the five had looked up were right in 228 of 244 cases, with half of them missing. None of the six games was finished on either side. |
| Dec 31 | 30 customer mails to a made-up bike shop, by Hydra and by one computer | Hydra took half the time, and four of its letters were in the wrong language, one greeted another customer, and three broke the shop's rules. It hadn't seen that the mails are a list, because each began "Email 1 (Claire Bennett):" right under the instructions, and the way it took instead checks nothing. The one computer had all of that right and left the order number out of 23 letters of 25. |
| Dec 30 | Which words get a model to put an answer into the right language? | Told only what's wrong with it, the model wrote it in the same wrong language again 6 times out of 8. Told which language to write in as well, 63 of 70 came right. What still held it back was a sentence meant to be fair: "Where the program is wrong about one, send that one as it was." Without it 201 of 210 came right, and with the mail's own words beside the order 140 of 140. In real piles a model still stood by its German answer now and then. Asked for once more by itself, that one came right as well: in 16 piles of 24 mails 51 answers went back, and all 384 were in the right language at the end. Chimera does it like that since 1.6.1. |
| Dec 30 | What does a model do that notices its own mistake in the middle of a reply? | It writes the answer again below, under the same number, at times with "wait, that's English" in between. In 2 of 12 piles the first try was no more than the mail's own question, once with the model's doubts behind it. The later answer is the right one, so Chimera takes it since 1.6.1, but only where there's a sign of a mistake: a second text under a number can also be a note or a source. |
| Dec 28 | Made-up myths once more: two by turns and in one pass, a third in one pass | Five films, graded without names. The turns got 4 and 3 stars, the one pass 3, 2 and 2. The big model's reply took 23 minutes, and its 3D models came from the other computers afterwards. In the one round of critics 1 of 5 repairs was kept in each scene. |
| Dec 27 | Does a model know a pile when it sees one? 67 made-up requests for Qwen 4 35B | Of 24 kept back until the wording was settled, 22 were judged right, and 23 after one more sentence. With eight more, about things that only have to differ, it was 31 of 32. What's judged wrong goes the usual way, which is slower. None of the 33 that are no pile was ever taken for one. It takes one to three seconds. |
| Dec 27 | Two made-up myths, planned by a model from one sentence each, and up to five rounds of critics | Thirteen rounds by three to four computers, 282 notes, 63 faults that two critics share, 43 repairs, 13 kept. Before a program named the line behind each fault it was 3 of 15, with it 10 of 28. |
| Dec 27 | How often one line covers a whole 3D scene | In 1 of 133 finished scenes. So it's a fault of scenes that several build without seeing each other's parts, and no check of its own in Chimera. |
| Dec 27 | 24 more piles on one computer, each the way somebody would ask for it: tables, receipts, small programs, limericks, things to make up | Every piece was there in all of them, and all but two were done within 100 seconds. 24 shops to make up took 70 seconds, where the usual way had taken 14.7 minutes and was cut off. Sixteen shops in JavaScript took 11.7 minutes, since every part was cut off halfway, and one of them stops with an error. |
| Dec 27 | 24 and 96 customer mails as a pile, on one computer | 1.7 and 8.7 minutes, nothing missing or there twice, 22 of 24 and 91 of 96 entirely right. |
| Dec 27 | The same model on five computers at once, 955 chats | Two to three times as fast for piles of small pieces, among them 24 shops and 24 tiny games. Better answers where the same thing is done several times and a program picks. With a program's check and two answers that agree, 95 of 96 mails were right. |
| Dec 27 | Three scenes from Greek myths, by five computers on one prompt, and by one | Fifteen 3D models, 47 tries at fifteen parts and at light and camera, 82 comparisons. By a person's stars, without names: five computers 4.3 of 5 on average, one model alone 2.7, alone with the finished 3D models 3.0. |
| Dec 27 | The street of shops and 24 tiny games, with stars from a person who saw no names | Built shop by shop the street got five stars, by five computers as by one. Written as one page it got one. The tiny games got 3.25 on average, the best of them five. |
| Dec 27 | One computer that answers four things at once | 96 mails in 5.5 minutes instead of 9.8. |
| Dec 27 | Six everyday jobs by one model, with a plan and a helper and by itself | All six right in the end with them, three without. A picture tool and a second look made the difference, not the splitting. |
| Dec 27 | The first scene full of things ordered in the app | Three computers made its eight things in ten minutes, and the page was black, for two slips in it. With both made harmless in 1.4.1 the very same page runs. |
| Dec 26 | 173 pictures, scenes and small games, with stars from a person who saw no names | 3.4 of 5. All twelve with five stars are by Qwen 4 35B. A few 3D models among shapes make a scene worse. |
| Dec 26 | Scenes full of 3D models, made by three computers | 57 things in one evening. The first scene had 41 pieces in it after three minutes. |
| Dec 26 | Finished 3D models, measured and looked at | Measuring found 13 of 14 characters whose skin follows the wrong bones, and accused one of 44 good ones. Two models that see judged 222 and 219 of 304 pictures right. |
| Dec 26 | Twelve small games with a planted fault, for one model in two roles | Ten found at least once, 33 of 63 tries right. |
| Dec 26 | Ten surfaces from a picture tool, mended | None joined by itself, nine did after it. |
| Dec 26 | Six broken pages, mended with and without the line that called | 16 of 18 repairs right with it, 7 of 18 without. |
| Dec 26 | Small 3D games from one message, with the same weather, on three computers | 19 of 20 run, 16 of them from the first reply: two to four minutes on the big MacBook, five to eight on the iMac Pro, five to seventeen on the gaming laptop. One can't be won, since it counts every station as passed. |
| Dec 26 | Eight 3D scenes with ready-made sky, water and weather, on four computers | 27 of 32 with the first reply, in one to seven minutes. |
| Dec 26 | Six pixel pictures that move, by Qwen 4 on four computers and by five smaller models | 22 of 24 with the first reply. None of the smaller models drew a picture. |
| Dec 26 | Pixel art and small pixel games, on three computers | With a kit of shapes, a set takes two to ten minutes and a game three to seven on the big MacBook. |
| Dec 26 | Five new tools in one night: films, surfaces, drawings, diagrams and plans | Films and surfaces are in use, drawings from pictures only for logos and signs. Diagrams and plans are in 1.4.0. |
| Dec 25 | 81 3D scenes by seven models, with stars from a person who saw no names | Qwen 4 35B ahead of two models several times its size. |
| Dec 25 | Six night scenes, with ready 3D models and all in code | Quicker with them, 71 minutes instead of 104, but no better as a whole. |
| Dec 25 | Sprites by eight small models | 0 of 43 good point by point, 20 of 66 with a kit of shapes. |
| Dec 25 | A lighthouse keeper's last night, a 3D game from one sentence | 22 minutes on two computers. Then six wishes in a player's words, 45 to 85 seconds each. |
| Dec 25 | A new 3D library, vgpu, against three.js | Still black after 39 and 45 minutes. In three.js the same scene had taken 9 and 20. |
| Dec 25 | A shooter from one sentence, made by three computers | Playable after 12 minutes, with eight new characters and props in it. |
| Dec 25 | Which line broke a 3D page, and why it's black | 4 of 4 mended with the line, 0 of 4 without. 3 of 3 with the reason, 1 of 3 without. |
| Dec 25 | Six 3D scenes, by two big models and five smaller ones | Hy4.1 Flash 37 points of 50 on average, Flash Next 12. Of the smaller ones Qwen 4 35B did best, with 24. |
| Dec 25 | Real work far into a long chat | 42 of 43 points at 100,000 and 200,000 tokens, 38 at 460,000. |
| Dec 24 to 25 | A window longer than the model was trained on | Twice as long works, three times doesn't. |
| Dec 24 | A book by three computers | 29 pages, ten messages, close to five hours. |
| Dec 24 | One, two, three and four answers at once | 67, 106, 137 and 160 tokens a second in all. |
| Dec 24 | A messy ledger to put right with a script | Qwen 4 35B alone got all of it right in 2.2 minutes, a long task over three computers in 3.8. |
| Dec 24 | 24 and 96 customer mails, one computer or three | One quick model alone was fastest. With helpers doing the same work, all 96 were right. |
| Dec 23 | One model in two roles | Five planted faults in five pages found and mended, 19 failed script tests down to 3. |
| Dec 22 to 23 | 14 models on a 2017 iMac Pro | Gemma 4 26B was the best pick. The ones too big for its card did best. |
| Dec 22 | Nine websites and four games, judged together | Painted pictures lift a website by almost three points. No game got past 6.25 of 10. |
| Dec 21 to 22 | A second night of teams: ten websites, two games | Sites with painted pictures came first twice. |
| Dec 21 | One model, or a team? Seven runs overnight | Alone won all three tasks. |
| Dec 16 to 19 | A 125B model's work moved onto the Mac's graphics chip | Over 80% faster on one prompt. Offered to InferSSD and taken in. |
| Dec 14 to 15 | Words or pictures, and a memory of every round | 81 of 81 right from words, 48% at most from pictures. |
| Dec 9 to 14 | 3D commands against Blender code, 20 jobs | 45 of 100 right against 32. |
| Dec 14 | Eight 3D models for a game | 4½ minutes with a gaming laptop's graphics card. |
| Dec 13 to 14 | Two MacBooks, one cable, one 60 GB model | About 29 tokens a second. |
| Dec 9 | One model split over Wi-Fi | 18 to 22% slower than one computer alone. |
| Dec 8 | A website copied from four screenshots | All 74 lines of text and every link right after 28 minutes. Then the model spent 47 more on one dot that sat 8 pixels off. |
| Dec 8 | A six-page site for a made-up studio | 96 minutes, 6,150 words, five 3D models in it, no page errors. |
| Dec 8 | Four long tasks on four computers | A Python module, a guide and a timer app in 3 to 8 minutes. A Blender still life took 38, about 12 of them lost to a model whose program crashed four times. |
| Dec 8 | Arms counted on 38 drawn characters | All 4 with extra arms caught, no false alarm. |
| Dec 4 to 5 | A dungeon game from one message, by four models | None could be played at first. After a round of fixes to Chimera one ran clean, in 166 minutes. |
| Dec 4 | Qwen 4 35B at 4 bits, 8 bits and full precision | The same answers. Only the speed changed. |
| Dec 2 | Hidden instructions on web pages | A narrow rule beat a strict one. |

</details>

<details>
<summary><b>October and November 2026</b></summary>

| Date | Test | What came of it |
|---|---|---|
| Nov 29 to 30 | A shooter with its own characters and props | Seven models in 14 minutes on one Mac. Eight in 25 with a MacBook's help. |
| Nov 28 | Seven machines built in Blender by a 9B model | Crude from words alone. With a spec sheet and ready-made parts, all seven passed. |
| Nov 28 | 20 everyday questions about a 720-page manual | The right page first for 15, once a small model sorted the finds. |
| Nov 28 | The same pages with thinking off | 116 seconds a page, not 182. |
| Nov 28 | 151 games and pages from templates, overnight | 68 of 73 ran clean on a 27B model, 55 of 78 on a 9B one. |
| Nov 9 | A whole game from one long prompt | 5 of 14 files. The model had guessed its own limits. |
| Nov 6 | A big model from one SSD and from two as one | 26% faster from two. |
| Nov 3 to 6 | Training data for a small worker model, six rounds | Not good enough yet ([notes](../worker-model/results/DATAGEN-SMOKE.md)). |
| Nov 1 | A model that looks at each finished picture | 15 of 27 broken scenes caught, no false alarm ([notes](joint-task-oct31.md)). |
| Oct 31 | Each step to whoever will finish it first | 342 seconds became 178. |
| Oct 31 | Crashed scripts, with the program's real names beside the error | 18 of 21 fixed, against 11. |
| Oct 31 | The first long task over three computers | 23 steps, none failed, and still no working script: every round wrote it anew instead of fixing it ([notes](joint-task-oct31.md)). |
| Oct 29 to 30 | A small helper model of our own, Hydra 1.0 | Good at plans, blind to flaws in long results ([notes](../helper-model/README.md)). |

</details>

Tried something like this yourself, or think we measured it wrong? [Open an issue](https://github.com/wo1fs-1fx/chimera/issues).
