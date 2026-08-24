// Command dbq runs one read-only SQL query against a retained run database
// and prints the rows tab-separated. Diagnostic tool; not part of the product.
package main

import (
	"database/sql"
	"fmt"
	"os"

	_ "modernc.org/sqlite"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: dbq <db-path> <sql>")
		os.Exit(2)
	}
	db, err := sql.Open("sqlite", "file:"+os.Args[1]+"?mode=ro")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	rows, err := db.Query(os.Args[2])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cols, _ := rows.Columns()
	fmt.Println(joinTabs(cols))
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out := make([]string, len(cols))
		for i, v := range vals {
			switch t := v.(type) {
			case []byte:
				out[i] = string(t)
			case nil:
				out[i] = "NULL"
			default:
				out[i] = fmt.Sprint(t)
			}
		}
		fmt.Println(joinTabs(out))
	}
}

func joinTabs(parts []string) string {
	s := ""
	for i, p := range parts {
		if i > 0 {
			s += "\t"
		}
		if len(p) > 200 {
			p = p[:200] + "..."
		}
		s += p
	}
	return s
}
