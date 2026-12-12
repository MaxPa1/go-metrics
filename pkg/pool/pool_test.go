package pool

import "testing"

type buffer struct{ data []byte }

func (b *buffer) Reset() { b.data = b.data[:0] }

func TestPool(t *testing.T) {
	p := New(func() *buffer { return &buffer{} })
	b := p.Get()
	b.data = append(b.data, 42)
	p.Put(b)

	if len(b.data) != 0 {
		t.Fatal("Put должен вызвать Reset перед возвратом объекта в пул")
	}
	if next := p.Get(); len(next.data) != 0 {
		t.Fatal("Get вернул буфер с данными предыдущего пользователя")
	}
}
