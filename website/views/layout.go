package views

// headBeforeTitle is main.html's head up to the title element, Play's bytes verbatim: static
// markup with no interpolation, kept as a literal because templ drops the indentation between
// elements and the raw-output suites pin it.
//
// The favicon href is what Play's @'/public/images/favicon.gif' reverse-routes to: the
// GET /images/ staticDir:public/images route of website/conf/routes, so it has no /public prefix.
const headBeforeTitle = `<!DOCTYPE html>
<html lang="en" class="theme-dark">
    <head>
        <title>Strategyboard - `

// headAfterTitle closes the title element and carries the static meta block, Bulma and Font
// Awesome from jsDelivr, then the slate theme and app.css. The forum words of the DESCRIPTION,
// SUBJECT and KEYWORDS went with the feature, so these three cells are re-worded.
const headAfterTitle = `</title>
        <meta http-equiv="Content-Type" content="text/html; charset=utf-8"/>
        <meta name="TITLE" content="Strategyboard OpenTTD Goal Server"/>
        <meta name="DESCRIPTION" content="Strategyboard is an OpenTTD Goal Server and leaderboard"/>
        <meta name="KEYWORDS" content="OpenTTD,Goal,Server,LeaderBoard"/>
        <meta name="SUBJECT" content="Strategyboard is an OpenTTD Goal Server and leaderboard"/>
        <meta name="CATEGORY" content="OpenTTD Game Goal Server"/>
        <meta name="REVISIT-AFTER" content="15 DAYS"/>
        <meta name="LANGUAGE" content="EN"/>
        <meta name="ROBOTS" content="All"/>
        <link rel="shortcut icon" type="image/gif" href="/images/favicon.gif" />
        <meta name="viewport" content="width=device-width, initial-scale=1.0">
        <!-- Bulma and Font Awesome come from jsDelivr; nothing of them is vendored here. -->
        <link rel="stylesheet" type="text/css" href="https://cdn.jsdelivr.net/npm/bulma@1.0.4/css/bulma.min.css" />
        <link rel="stylesheet" type="text/css" href="https://cdn.jsdelivr.net/npm/@fortawesome/fontawesome-free@7.3.1/css/all.min.css" />
        <!-- Bulmaswatch's slate, rewritten as Bulma 1.0.4 custom properties; see the file header. -->
        <link rel="stylesheet" type="text/css" href="/public/stylesheets/theme-slate.css" />
        <link rel="stylesheet" type="text/css" href="/public/stylesheets/app.css" />
    </head>
`

// burgerJS is the whole of the app's JavaScript: Bulma 1.0.4 ships none. Kept verbatim from
// app/views/main.html, comment included, because raw-output suites pin these bytes.
const burgerJS = `<!-- Bulma ships no JavaScript: these lines are the whole burger toggle. -->
        <script type="text/javascript">
            document.querySelectorAll('.navbar-burger').forEach(function (burger) {
                burger.addEventListener('click', function () {
                    var menu = document.getElementById(burger.dataset.target);
                    burger.classList.toggle('is-active');
                    menu.classList.toggle('is-active');
                });
            });
        </script>
`
