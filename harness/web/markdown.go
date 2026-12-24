package web

import (
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
)

const (
	// minPageText is the least text a page, or its main part, is taken to
	// hold.
	minPageText = 200
	// manyLinks is how many links make a list one that leads elsewhere, when
	// linkShare of its text, in percent, is theirs.
	manyLinks = 10
	linkShare = 90
)

// needsBrowser is what the model is told of a page that holds scripts and
// next to no text.
const needsBrowser = "[The page holds next to no text of its own: it needs a browser to draw it.]"

// decoded is the answer's text in UTF-8, from the encoding that its site or the
// page itself names.
func (d download) decoded() (string, error) {
	from, name, certain := charset.DetermineEncoding(d.body, d.header)
	// charset looks at the head alone, and takes windows-1252 when nothing in it says otherwise.
	if !certain && name == "windows-1252" && utf8.Valid(d.body) {
		return string(d.body), nil
	}
	text, err := from.NewDecoder().Bytes(d.body)
	return string(text), err
}

// document is an answer as text.
type document struct {
	// title is what an HTML page states, or "".
	title, text string
	// undrawn is set for a page that holds scripts and next to no text.
	undrawn bool
}

// markdown is an HTML page with its main part as Markdown, with whole links, an
// image as the text that describes it, and the long lists of links at the end,
// so that a cut keeps the text.
func markdown(d download) (document, error) {
	source, err := d.decoded()
	if err != nil {
		return document{}, err
	}
	root, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return document{}, err
	}
	var p document
	if t := find(root, func(n *html.Node) bool { return n.DataAtom == atom.Title }); t != nil {
		p.title = oneLine(textOf(t))
	}
	from := baseOf(root, d.url)
	scripted := find(root, func(n *html.Node) bool { return n.DataAtom == atom.Script }) != nil
	drop(root, atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Iframe, atom.Svg, atom.Head)
	describeImages(root)
	cleanLinks(root)
	part := mainPart(root)
	moveLinkLists(part)
	convert := converter.NewConverter(converter.WithPlugins(base.NewBasePlugin(),
		commonmark.NewCommonmarkPlugin(commonmark.WithLinkEmptyContentBehavior(commonmark.LinkBehaviorSkip), commonmark.WithListEndComment(false)),
		table.NewTablePlugin(table.WithCellPaddingBehavior(table.CellPaddingBehaviorMinimal), table.WithSkipEmptyRows(true))))
	out, err := convert.ConvertNode(part, converter.WithDomain(from.String()))
	if err != nil {
		return document{}, err
	}
	p.text = strings.TrimSpace(string(out))
	p.undrawn = scripted && len(p.text) < minPageText
	return p, nil
}

// baseOf is the address the links of a page at own count from: the one its first
// base element with an address states, or own.
func baseOf(root *html.Node, own *url.URL) *url.URL {
	element := find(root, func(n *html.Node) bool { return n.DataAtom == atom.Base && attribute(n, "href") != "" })
	if element == nil {
		return own
	}
	stated, err := own.Parse(strings.TrimSpace(attribute(element, "href")))
	if err != nil {
		return own
	}
	return stated
}

// mainPart is the part of a page that holds its text: its main element, else
// its one article, else all of it. What leads to other pages is dropped.
func mainPart(root *html.Node) *html.Node {
	main := find(root, func(n *html.Node) bool { return n.DataAtom == atom.Main || attribute(n, "role") == "main" })
	if main == nil {
		main = find(root, func(n *html.Node) bool { return n.DataAtom == atom.Article })
	}
	if main != nil && len(oneLine(textOf(main))) >= minPageText {
		drop(main, atom.Nav, atom.Footer)
		return main
	}
	drop(root, atom.Nav, atom.Footer)
	return root
}

// find returns the first element under n that is wanted, or nil.
func find(n *html.Node, wanted func(*html.Node) bool) *html.Node {
	for child := range n.Descendants() {
		if child.Type == html.ElementNode && wanted(child) {
			return child
		}
	}
	return nil
}

// drop removes the elements of kinds under n.
func drop(n *html.Node, kinds ...atom.Atom) {
	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == html.ElementNode && slices.Contains(kinds, child.DataAtom) {
			n.RemoveChild(child)
		} else {
			drop(child, kinds...)
		}
		child = next
	}
}

// describeImages puts the text that describes an image in its place, since
// its address says nothing to the model and can be long.
func describeImages(n *html.Node) {
	for child := range n.Descendants() {
		if child.Type == html.ElementNode && child.DataAtom == atom.Img {
			described := oneLine(attribute(child, "alt"))
			*child = html.Node{Parent: child.Parent, PrevSibling: child.PrevSibling, NextSibling: child.NextSibling, Type: html.TextNode, Data: described}
		}
	}
}

// cleanLinks leaves of each link its text and its address, and makes a link
// that leads to no other page plain text: one within the page, whose mark
// beside a heading goes, and one that runs a script.
func cleanLinks(root *html.Node) {
	var links []*html.Node
	for n := range root.Descendants() {
		if n.Type == html.ElementNode && n.DataAtom == atom.A {
			links = append(links, n)
		}
	}
	for _, link := range links {
		address := strings.TrimSpace(attribute(link, "href"))
		link.Attr = []html.Attribute{{Key: "href", Val: address}}
		within := strings.HasPrefix(address, "#")
		if within && !strings.ContainsFunc(textOf(link), isWord) {
			link.Parent.RemoveChild(link)
		} else if within || address == "" || strings.HasPrefix(address, "javascript:") {
			link.DataAtom, link.Data, link.Attr = atom.Span, "span", nil
		}
	}
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// moveLinkLists moves each long list of links under part, such as the menus
// a page draws as lists, to its end.
func moveLinkLists(part *html.Node) {
	var lists []*html.Node
	var look func(n *html.Node)
	look = func(n *html.Node) {
		for child := range n.ChildNodes() {
			if (child.DataAtom == atom.Ul || child.DataAtom == atom.Ol) && leadsElsewhere(child) {
				lists = append(lists, child)
			} else {
				look(child)
			}
		}
	}
	look(part)
	end := part
	if body := find(part, func(n *html.Node) bool { return n.DataAtom == atom.Body }); body != nil {
		end = body
	}
	for _, list := range lists {
		list.Parent.RemoveChild(list)
		end.AppendChild(list)
	}
}

// leadsElsewhere reports whether a list is a long one of links alone.
func leadsElsewhere(list *html.Node) bool {
	links, linked := 0, 0
	for n := range list.Descendants() {
		if n.Type == html.ElementNode && n.DataAtom == atom.A {
			links++
			linked += inkOf(n)
		}
	}
	return links >= manyLinks && linked*100 >= inkOf(list)*linkShare
}

// inkOf is how much text is under n, white space left out.
func inkOf(n *html.Node) int { return len(strings.Join(strings.Fields(textOf(n)), "")) }

// attribute is the value of an attribute of n, or "".
func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// textOf is the text under n.
func textOf(n *html.Node) string {
	var b strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}
