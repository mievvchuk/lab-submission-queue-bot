"""Single place for journal structure: columns per work and the attestation split."""
from math import floor, fsum

from queue_bot.services.catalog_settings import settings
from queue_bot.services.lesson_scheduler import subject_name

# Tests are stored as lab numbers TEST_BASE + n, so no schema change is needed.
TEST_BASE = 50
# Фактичні результати, які студент вносить сам. Вони не входять до середніх балів.
RESULT_NUMBERS = {'attestation': (1, 2), 'semester': (1,), 'exam': (1,), 'credit': (1,)}
_RESULT_TITLES = {'semester': 'Семестрова оцінка', 'exam': 'Екзамен', 'credit': 'Залік'}
DEFAULT = {'parts': [1], 'first': 1, 'title': 'Оцінка'}
def layout(name):
    key = subject_name(name)
    if settings.get("coursework") and key == subject_name(settings["coursework"]):
        return {"coursework_for": subject_name(settings["parent"]), "labs": [
            {"number": 1, "parts": 1, "optional_last": False, "title": "Курсова робота", "attestation": None},
        ]}
    conf = next((item for label, item in settings.get("structure", {}).items()
                 if subject_name(label) == key), DEFAULT)
    title = conf.get('title', 'ЛР')
    single = conf['parts'] == [1] and 'tests' not in conf
    labs = [{'number': n, 'parts': parts, 'optional_last': conf.get('optional', False),
             'title': title if single else f'{title} {n}', 'attestation': 1 if n <= conf['first'] else 2}
            for n, parts in enumerate(conf['parts'], 1)]
    labs += [{'number': TEST_BASE + n, 'parts': 1, 'optional_last': False, 'title': f'Тест {n}',
              'attestation': 1 if n <= conf['first_tests'] else 2}
             for n in range(1, conf.get('tests', 0) + 1)]
    return {'labs': labs}


def is_result(kind, number):
    return number in RESULT_NUMBERS.get(kind, ())


def result_title(kind, number):
    if kind == 'attestation':
        return f'Атестація {number} · фактично' if is_result(kind, number) else f'Атестація {number} (раніше)'
    return _RESULT_TITLES[kind]


def credit_text(grade):
    return 'Зараховано' if grade else 'Не зараховано'


def coursework_grade(cells):
    return next((cell["grade"] for cell in cells
                 if (cell["kind"], cell["number"], cell["part"]) == ("lab", 1, 1)), None)


def _whole_mark(mean):
    below = floor(mean)
    return below + int(mean - below >= 0.5)


def attestation_grade(stats):
    """The mark a student actually received wins over the one computed from works."""
    if stats.get("actual") is not None:
        return stats["actual"]
    average = stats.get("average")
    if "attestation_grade" in stats:
        return stats["attestation_grade"]
    return _whole_mark(average) if average is not None else None


def summary(subject, cells, *, coursework_cells=None):
    """Keep raw averages while deriving whole attestation marks from the unrounded mean."""
    def stats(values, required, *, attestation=False):
        mean = sum(values) / len(values) if values else None
        result = {'average': round(mean, 2) if mean is not None else None,
                  'filled': len(values), 'total': max(required, len(values))}
        if attestation:
            result["attestation_grade"] = _whole_mark(fsum(values) / len(values)) if values else None
        return result

    if subject.get("coursework_for"):
        grade = coursework_grade(cells)
        return {"all": stats([] if grade is None else [grade], 1)}

    works = {w['number']: w for w in subject['labs']}
    grades = {1: [], 2: []}
    totals = {1: 0, 2: 0}
    for work in works.values():
        totals[work['attestation']] += work['parts'] - work['optional_last']
    for cell in cells:
        work = works.get(cell['number'])
        if cell['kind'] == 'lab' and work:
            grades[work['attestation']].append(cell['grade'])

    if coursework_cells is not None:
        totals[2] += 1
        grade = coursework_grade(coursework_cells)
        if grade is not None:
            grades[2].append(grade)

    result = {
        '1': stats(grades[1], totals[1], attestation=True),
        '2': stats(grades[2], totals[2], attestation=True),
        'all': stats(grades[1] + grades[2], totals[1] + totals[2]),
    }
    for cell in cells:
        if cell['kind'] == 'attestation' and is_result(cell['kind'], cell['number']):
            result[str(cell['number'])]['actual'] = cell['grade']
    return result
