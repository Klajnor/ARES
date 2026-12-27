package storage

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// forEachLine читает строки произвольной длины без потолка bufio.Scanner (ErrTooLong):
// AddMessage пишет строки без лимита, поэтому лимит чтения ломал бы сессию.
// Колбэк получает обрезанную строку (включая последнюю без '\n'); пустые строки он пропускает сам.
// Ошибка колбэка прерывает чтение и возвращается вызывающему.
func forEachLine(r io.Reader, fn func(line string) error) error {
	reader := bufio.NewReaderSize(r, 64*1024)
	for {
		data, err := reader.ReadString('\n')
		if len(data) > 0 {
			if fnErr := fn(strings.TrimSpace(data)); fnErr != nil {
				return fnErr
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}
