(async () => {
    'use strict';

    const report = document.querySelector('main.report-page');
    const landscape = report.classList.contains('landscape');
    const style = document.createElement('style');
    style.textContent = `
        @page { size: A4 ${landscape ? 'landscape' : 'portrait'}; margin: 0; }
        .report-panel[data-paginating] { display: block; }
        .page {
            margin: 0;
            height: ${landscape ? 210 : 297}mm;
            display: flex;
            flex-direction: column;
            overflow: hidden;
        }
        .page:not(:last-of-type) { break-after: page; }
        .page > .report-header, .page > .report-footer, .page-tab-title { flex: none; }
        .page-tab-title { margin: 0 0 14px; color: #4c5773; font-size: 16px; }
        .page-body { flex: 1; min-height: 0; display: flow-root; }
        .page-snapshot { display: none; }
        @media print {
            .page { position: relative; }
            .page-snapshot {
                display: block;
                position: absolute;
                top: 0;
                left: 0;
                pointer-events: none;
                z-index: 1;
            }
        }
    `;
    document.head.append(style);

    const panels = [...report.querySelectorAll('.report-panel')];
    for (const panel of panels) panel.dataset.paginating = '';

    const waitForCharts = async () => {
        if (!document.querySelector('[data-chart]')) return;
        document.dispatchEvent(new Event('change'));
        while (document.body.dataset.chartsReady !== '1') {
            await new Promise(resolve => setTimeout(resolve, 16));
        }
    };
    await document.fonts.ready;
    await waitForCharts();

    const header = report.querySelector('.report-header');
    const footer = report.querySelector('.report-footer');
    const pages = [];

    function newPage(tab, showTitle = false) {
        const page = document.createElement('article');
        page.className = `${report.className} page`;
        if (tab.dataset.tabId !== undefined) page.dataset.tabId = tab.dataset.tabId;
        if (header) page.append(header.cloneNode(true));
        if (showTitle && tab.hasAttribute('aria-labelledby')) {
            const title = document.getElementById(tab.getAttribute('aria-labelledby'))?.textContent.trim();
            if (title) {
                const heading = document.createElement('h2');
                heading.className = 'page-tab-title';
                heading.textContent = title;
                page.append(heading);
            }
        }
        const body = document.createElement('div');
        body.className = 'page-body';
        page.append(body);
        if (footer) page.append(footer.cloneNode(true));
        document.body.append(page);
        pages.push(page);
        return body;
    }

    const fits = (node, body) => node.getBoundingClientRect().bottom <= body.getBoundingClientRect().bottom;

    function rowsOf(table) {
        if (!table) return [];
        return [...table.tBodies, ...[table.tFoot].filter(Boolean)].flatMap(section =>
            [...section.rows].filter(row => !row.classList.contains('table-group')));
    }

    function startTable(part, row) {
        const block = part.block.cloneNode(false);
        if (part.next) block.style.removeProperty('min-height');
        const wrapper = part.table.parentElement.cloneNode(false);
        const table = part.table.cloneNode(false);
        const title = part.block.querySelector('.blk-title');
        if (title) block.append(title.cloneNode(true));
        for (const child of part.table.children) {
            if (child.matches('colgroup, thead')) table.append(child.cloneNode(true));
        }
        wrapper.append(table);
        block.append(wrapper);
        row.append(block);
        return table;
    }

    function fillTable(part, table, row, body) {
        let sourceSection;
        let section;
        const first = part.next;
        while (part.next < part.rows.length) {
            const sourceRow = part.rows[part.next];
            if (sourceRow.parentElement !== sourceSection) {
                sourceSection = sourceRow.parentElement;
                section = sourceSection.cloneNode(false);
                const heading = sourceSection.querySelector('.table-group');
                if (heading) section.append(heading.cloneNode(true));
                table.append(section);
            }
            const clone = sourceRow.cloneNode(true);
            const note = part.next === part.rows.length - 1 ? part.note?.cloneNode(true) : null;
            section.append(clone);
            if (note) table.parentElement.after(note);
            if (!fits(row, body)) {
                clone.remove();
                note?.remove();
                if (!section.querySelector('tr:not(.table-group)')) section.remove();
                break;
            }
            part.next++;
        }
        return part.next > first;
    }

    function oversized(part, path) {
        const error = { code: 'block_too_tall', path: `${path}/blocks/${part.index}`, block: part.block.dataset.blockId };
        window.__paginationError = error;
        return error;
    }

    function fillFragment(parts, fragment, body, first) {
        const tables = [];
        for (const part of parts) {
            if (part.next < part.rows.length) {
                tables.push([part, startTable(part, fragment)]);
            } else if (first && !part.rows.length) {
                fragment.append(part.block);
            } else {
                // A finished block keeps its grid columns on the continuation.
                const placeholder = document.createElement('div');
                placeholder.style.gridColumn = part.block.style.gridColumn;
                fragment.append(placeholder);
            }
            if (!fits(fragment, body)) return part;
        }
        for (const [part, table] of tables) {
            if (!fillTable(part, table, fragment, body)) return part;
        }
    }

    function splitRow(row, body, tab, path) {
        const parts = [...row.children].map((block, index) => {
            const table = block.querySelector('.report-table');
            return { block, index, table, rows: rowsOf(table), note: block.querySelector('.table-limit'), next: 0 };
        });
        row.remove();
        let first = true;
        for (;;) {
            const fragment = row.cloneNode(false);
            body.append(fragment);
            const failure = fillFragment(parts, fragment, body, first);
            if (failure) {
                if (!first || !body.previousElementSibling?.matches('.page-tab-title')) {
                    return { error: oversized(failure, path) };
                }
                fragment.remove();
                for (const part of parts) part.next = 0;
                body = newPage(tab);
                continue;
            }
            if (parts.every(part => part.next === part.rows.length)) return { body };
            first = false;
            body = newPage(tab);
        }
    }

    for (const [tabIndex, tab] of (panels.length ? panels : [report]).entries()) {
        let body = newPage(tab, true);
        const rows = [...tab.querySelectorAll('.report-row')];
        for (const [rowIndex, row] of rows.entries()) {
            body.append(row);
            if (fits(row, body)) continue;
            if (body.childElementCount > 1) {
                body = newPage(tab);
                body.append(row);
                if (fits(row, body)) continue;
            }
            const path = `${panels.length ? `/tabs/${tabIndex}` : ''}/rows/${rowIndex}`;
            const result = splitRow(row, body, tab, path);
            if (result.error) return { error: result.error };
            body = result.body;
        }
    }

    report.remove();
    await waitForCharts();
    const clips = pages.map(page => {
        const { x, y, width, height } = page.getBoundingClientRect();
        return { x: x + window.scrollX, y: y + window.scrollY, width, height, scale: 1 };
    });
    return { clips };
})()
