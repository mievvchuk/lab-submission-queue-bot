"""Authoring only: synthesize Ukrainian guide narration, then pad each scene.

python scripts/narrate_help_videos.py OUTPUT_DIRECTORY FFMPEG [optional-topic]
Requires edge-tts. Sends only the public instructional script to the voice service.
The bot and Render do not need edge-tts, FFmpeg, or a speech API key.
"""
import asyncio
import hashlib
import json
import re
import subprocess
import sys
from pathlib import Path

NARRATION = {
    "voice": "uk-UA-PolinaNeural",
    "rate": "-5%",
    "guides": {
        "join": [
            {
                "seconds": 4,
                "text": "Як записатися в чергу."
            },
            {
                "seconds": 8,
                "text": "Відкрий черги. Обери предмет та переглянь вільні місця."
            },
            {
                "seconds": 8,
                "text": "Познач лабораторні. Натисни: Продовжити."
            },
            {
                "seconds": 7,
                "text": "Обери час здачі та продовжуй."
            },
            {
                "seconds": 7,
                "text": "Обери вільне місце. Продовжуй та перевір деталі запису."
            },
            {
                "seconds": 6,
                "text": "Підтвердь запис. Твоє місце збережене."
            }
        ],
        "complete": [
            {
                "seconds": 5,
                "text": "Покажу, як завершити здачу лабораторних."
            },
            {
                "seconds": 7,
                "text": "Відкрий черги та обери предмет зі своїм записом."
            },
            {
                "seconds": 7,
                "text": "Натисни: Здав лабораторні. Обери роботи, які здав."
            },
            {
                "seconds": 7,
                "text": "Познач лише здану роботу. Натисни: Підтвердити здачу."
            },
            {
                "seconds": 7,
                "text": "Нездана робота залишається в черзі. Твоє місце зберігається."
            },
            {
                "seconds": 7,
                "text": "Остання робота завершується без уточнень. Натисни: Здав."
            }
        ],
        "swap": [
            {
                "seconds": 5,
                "text": "На відповідь є десять хвилин."
            },
            {
                "seconds": 7,
                "text": "Відкрий профіль і обери «Обміни»."
            },
            {
                "seconds": 7,
                "text": "Перевір учасників і місця. Таймер показує залишок часу."
            },
            {
                "seconds": 7,
                "text": "Натисни: Прийняти. Або відхили запит."
            },
            {
                "seconds": 7,
                "text": "Місця оновилися. Для наступного обміну потрібен новий запит."
            },
            {
                "seconds": 7,
                "text": "Для нового запиту натисни іншого учасника в черзі."
            }
        ],
        "appearance": [
            {
                "seconds": 5,
                "text": "Налаштуй вигляд під себе."
            },
            {
                "seconds": 7,
                "text": "Натисни значок палітри у верхній панелі."
            },
            {
                "seconds": 7,
                "text": "Обери тему. Системна повторює налаштування твого пристрою."
            },
            {
                "seconds": 7,
                "text": "Обери акцентний колір кнопок та підсвічування."
            },
            {
                "seconds": 7,
                "text": "Для меншої кількості анімацій увімкни: Зменшений рух."
            },
            {
                "seconds": 7,
                "text": "Натисни: Готово. Оформлення зберігається автоматично."
            }
        ],
        "install-phone": [
            {
                "seconds": 5,
                "text": "Відкрий мініапку в браузері та увійди."
            },
            {
                "seconds": 7,
                "text": "Відкрий профіль. Застосунок працюватиме окремо від Телеграму."
            },
            {
                "seconds": 7,
                "text": "Натисни: Встановити. Прочитай підказку браузера."
            },
            {
                "seconds": 7,
                "text": "Айфон: у Сафарі натисни Поділитися, потім: На початковий екран."
            },
            {
                "seconds": 7,
                "text": "Андроїд: обери встановлення в меню Хрому. Підтвердь дію."
            },
            {
                "seconds": 7,
                "text": "Запускай мініапку з нової іконки."
            }
        ],
        "install-desktop": [
            {
                "seconds": 5,
                "text": "Відкрий сайт мініапки та увійди."
            },
            {
                "seconds": 7,
                "text": "У бічному меню відкрий свій профіль."
            },
            {
                "seconds": 7,
                "text": "Натисни: Встановити. Прочитай підказку браузера."
            },
            {
                "seconds": 7,
                "text": "Натисни значок встановлення біля адреси або відповідний пункт меню."
            },
            {
                "seconds": 7,
                "text": "Підтвердь встановлення у вікні браузера."
            },
            {
                "seconds": 7,
                "text": "Готово. Мініапка відкриватиметься окремим вікном."
            }
        ]
    }
}


async def main():
    import edge_tts

    output = Path(sys.argv[1]).resolve()
    output.mkdir(parents=True, exist_ok=True)
    ffmpeg = sys.argv[2]
    topic = sys.argv[3] if len(sys.argv) > 3 else None
    script = NARRATION
    violations = []
    for name, scenes in script['guides'].items():
        if topic and topic != name:
            continue
        inputs, filters = [], []
        for index, scene in enumerate(scenes):
            signature = hashlib.sha256((script['voice'] + script['rate'] + scene['text']).encode()).hexdigest()[:10]
            clip = output / f'{name}-{index + 1}-{signature}.mp3'
            # Keeping intermediates makes repeat recordings independent of the provider.
            if not clip.exists() or not clip.stat().st_size:
                for attempt in range(3):
                    try:
                        await edge_tts.Communicate(scene['text'], script['voice'], rate=script['rate']).save(str(clip))
                        break
                    except Exception:
                        if attempt == 2:
                            raise
                        await asyncio.sleep(2)
            probe = subprocess.run([ffmpeg, '-hide_banner', '-i', str(clip)], capture_output=True, text=True)
            match = re.search(r'Duration: (\d+):(\d+):(\d+\.\d+)', probe.stderr)
            if not match:
                raise RuntimeError(f'Cannot measure {clip}: {probe.stderr}')
            hours, minutes, seconds = map(float, match.groups())
            duration = hours * 3600 + minutes * 60 + seconds
            if duration + .8 > scene['seconds']:
                violations.append(f'{name} scene {index + 1}: voice {duration:.2f}s exceeds scene {scene["seconds"]}s; shorten text, never clip words')
            inputs += ['-i', str(clip)]
            filters.append(f'[{index}:a]aresample=48000,adelay=400:all=1,apad,atrim=duration={scene["seconds"]},asetpts=PTS-STARTPTS[a{index}]')
            print(f'{name} {index + 1}: {duration:.2f}s voice / {scene["seconds"]}s scene', flush=True)
        if any(message.startswith(name + ' scene ') for message in violations):
            continue
        filters.append(''.join(f'[a{i}]' for i in range(len(scenes))) + f'concat=n={len(scenes)}:v=0:a=1,loudnorm=I=-16:TP=-1.5:LRA=7[voice]')
        subprocess.run([ffmpeg, '-y', '-hide_banner', '-loglevel', 'error', *inputs, '-filter_complex', ';'.join(filters), '-map', '[voice]', '-ar', '48000', '-ac', '1', str(output / f'guide-{name}.wav')], check=True)
    if violations:
        raise RuntimeError('\n'.join(violations))


if __name__ == '__main__':
    if sys.argv[1:] == ['--print-script']:
        print(json.dumps(NARRATION))
    else:
        asyncio.run(main())
